#include "hymttranslate.h"

#include <fcitx-config/iniparser.h>
#include <fcitx-utils/event.h>
#include <fcitx-utils/eventdispatcher.h>
#include <fcitx-utils/log.h>
#include <fcitx-utils/standardpaths.h>
#include <fcitx/candidatelist.h>
#include <fcitx/event.h>
#include <fcitx/inputcontext.h>
#include <fcitx/inputcontextmanager.h>
#include <fcitx/inputmethodentry.h>
#include <fcitx/inputpanel.h>
#include <fcitx/statusarea.h>
#include <fcitx/text.h>
#include <fcitx/userinterface.h>
#include <fcitx/userinterfacemanager.h>

#include <chrono>
#include <ctime>
#include <utility>

namespace fcitx {
namespace {

constexpr char kConfigFile[] = "hymttranslate.conf";

bool matchesKeyList(const KeyEvent &event, const KeyList &keys) {
    const Key normKey = event.key().normalize();
    const Key normOrig = event.origKey().normalize();
    for (const auto &target : keys) {
        const Key normTarget = target.normalize();
        if (normKey.check(normTarget) || normOrig.check(normTarget)) {
            return true;
        }
    }
    return false;
}

} // namespace

HyMtTranslateEngine::HyMtTranslateEngine(Instance *instance)
    : instance_(instance), stateFactory_([this](InputContext &) {
          return new HyMtContextState(config_.autoTranslate.value());
      }),
      cache_(256), alive_(std::make_shared<std::atomic<bool>>(true)) {
    readAsIni(config_, StandardPathsType::PkgConfig, kConfigFile);
    instance_->inputContextManager().registerProperty("hymtTranslateState",
                                                      &stateFactory_);

    instance_->userInterfaceManager().registerAction("hymttranslate-toggle",
                                                     &statusAction_);
    statusActionConn_ = statusAction_.connect<SimpleAction::Activated>(
        [this](InputContext *ic) { toggleAutoTranslate(ic, true); });
    instance_->userInterfaceManager().registerAction(
        "hymttranslate-switch-provider", &switchProviderAction_);
    switchProviderActionConn_ =
        switchProviderAction_.connect<SimpleAction::Activated>(
            [this](InputContext *ic) { switchProvider(ic); });
    instance_->userInterfaceManager().registerAction(
        "hymttranslate-test-connection", &testConnectionAction_);
    testConnectionActionConn_ =
        testConnectionAction_.connect<SimpleAction::Activated>(
            [this](InputContext *ic) { enqueueConnectionProbe(ic); });
    instance_->inputContextManager().foreach ([this](InputContext *ic) {
        attachStatusAction(ic);
        return true;
    });
    syncStatusAction();

    eventWatchers_.push_back(instance_->watchEvent(
        EventType::InputContextKeyEvent, EventWatcherPhase::PreInputMethod,
        [this](Event &event) { onKeyEvent(static_cast<KeyEvent &>(event)); }));

    eventWatchers_.push_back(instance_->watchEvent(
        EventType::InputContextUpdateUI, EventWatcherPhase::PreInputMethod,
        [this](Event &event) {
            onUpdateUI(static_cast<InputContextUpdateUIEvent &>(event));
        }));

    auto makeSyncContextWatcher = [this](bool restoreBuffer) {
        return [this, restoreBuffer](Event &event) {
            auto &icEvent = static_cast<InputContextEvent &>(event);
            if (auto *ic = icEvent.inputContext()) {
                attachStatusAction(ic);
                syncStatusAction(ic);
                if (restoreBuffer) {
                    if (auto *state = ic->propertyFor(&stateFactory_);
                        state && state->autoTranslateActive &&
                        !state->panel.sentenceBuffer.empty()) {
                        refreshBufferPanel(ic, state, true);
                    }
                }
            }
        };
    };

    eventWatchers_.push_back(instance_->watchEvent(
        EventType::InputContextFocusIn, EventWatcherPhase::PostInputMethod,
        makeSyncContextWatcher(true)));

    eventWatchers_.push_back(instance_->watchEvent(
        EventType::InputContextSwitchInputMethod,
        EventWatcherPhase::PostInputMethod, makeSyncContextWatcher(false)));

    auto makeClearPanelWatcher = [this](bool clearBuffer) {
        return [this, clearBuffer](Event &event) {
            auto &icEvent = static_cast<InputContextEvent &>(event);
            if (auto *ic = icEvent.inputContext()) {
                bool hadActiveWork = false;
                if (auto *state = ic->propertyFor(&stateFactory_)) {
                    hadActiveWork = !state->panel.activePreviewSource.empty() ||
                                    !state->panel.pendingCommitSource.empty();
                    if (clearBuffer) {
                        state->clearAll();
                    } else {
                        state->pauseForFocusOut();
                    }
                }
                if (hadActiveWork) {
                    cancelActiveTasks();
                }
                updatePanelDisplay(ic, "", "", false, false);
            }
        };
    };

    eventWatchers_.push_back(instance_->watchEvent(
        EventType::InputContextReset, EventWatcherPhase::PostInputMethod,
        makeClearPanelWatcher(true)));

    eventWatchers_.push_back(instance_->watchEvent(
        EventType::InputContextFocusOut, EventWatcherPhase::PostInputMethod,
        makeClearPanelWatcher(false)));

    commitFilterConn_ = instance_->connect<Instance::CommitFilter>(
        [this](InputContext *ic, std::string &orig) {
            onCommitFilter(ic, orig);
        });

    workerThread_ = std::thread(&HyMtTranslateEngine::workerLoop, this);
}

HyMtTranslateEngine::~HyMtTranslateEngine() {
    alive_->store(false, std::memory_order_release);
    {
        std::lock_guard<std::mutex> lock(taskMutex_);
        stopping_ = true;
        scheduler_.clearPending();
        scheduler_.cancelActive();
        pendingProbe_.reset();
    }
    taskCv_.notify_all();
    if (workerThread_.joinable()) {
        workerThread_.join();
    }
    instance_->userInterfaceManager().unregisterAction(&testConnectionAction_);
    instance_->userInterfaceManager().unregisterAction(&switchProviderAction_);
    instance_->userInterfaceManager().unregisterAction(&statusAction_);
}

void HyMtTranslateEngine::reloadConfig() {
    readAsIni(config_, StandardPathsType::PkgConfig, kConfigFile);
    const auto nextCfg = currentRequestConfig();
    if (lastLoadedReqCfg_.has_value() &&
        !hymt::sameTranslationParams(*lastLoadedReqCfg_, nextCfg)) {
        cache_.clear();
        cancelActiveTasks();
        if (auto *ic = instance_->lastFocusedInputContext()) {
            if (auto *state = ic->propertyFor(&stateFactory_)) {
                state->cancelPreview();
                applyPanelState(ic, state, true);
            }
        }
    }
    lastLoadedReqCfg_ = nextCfg;
    syncStatusAction();
}

void HyMtTranslateEngine::setConfig(const RawConfig &config) {
    const bool prevAutoTranslate = config_.autoTranslate.value();
    const auto prevCfg = currentRequestConfig();
    config_.load(config, true);
    safeSaveAsIni(config_, StandardPathsType::PkgConfig, kConfigFile);
    if (config_.autoTranslate.value() != prevAutoTranslate) {
        const bool nextActive = config_.autoTranslate.value();
        instance_->inputContextManager().foreach (
            [this, nextActive](InputContext *ic) {
                if (auto *state = ic->propertyFor(&stateFactory_)) {
                    state->autoTranslateActive = nextActive;
                }
                return true;
            });
    }
    const auto nextCfg = currentRequestConfig();
    const bool providerChanged = prevCfg.endpoint != nextCfg.endpoint ||
                                 prevCfg.model != nextCfg.model ||
                                 prevCfg.apiKey != nextCfg.apiKey;
    reloadConfig();
    if (providerChanged) {
        enqueueConnectionProbe(instance_->lastFocusedInputContext());
    }
}

std::string HyMtTranslateEngine::primaryTargetLanguage() const {
    return TargetLanguageToString(config_.targetLanguage.value());
}

std::string HyMtTranslateEngine::secondTargetLanguage() const {
    return TargetLanguageToString(config_.secondTargetLanguage.value());
}

hymt::TargetLanguageInfo
HyMtTranslateEngine::effectiveTargetFor(std::string_view source) const {
    if (source.empty()) {
        return hymt::resolveTargetLanguage(primaryTargetLanguage());
    }
    return hymt::resolveEffectiveTarget(source, primaryTargetLanguage(),
                                        secondTargetLanguage(),
                                        config_.autoDirection.value());
}

std::string HyMtTranslateEngine::currentProviderLabel() const {
    return ProviderSlotToString(config_.activeProvider.value());
}

hymt::RequestConfig HyMtTranslateEngine::currentRequestConfig(
    std::string_view targetLanguage) const {
    hymt::RequestConfig req;
    if (config_.activeProvider.value() == ProviderSlot::Secondary) {
        const auto &sec = config_.secondary.value();
        req.endpoint = sec.endpoint.value();
        req.model = sec.model.value();
        req.apiKey =
            hymt::resolveApiKey(sec.apiKey.value(), sec.apiKeyEnvVar.value());
    } else {
        req.endpoint = config_.endpoint.value();
        req.model = config_.model.value();
        req.apiKey = hymt::resolveApiKey(config_.apiKey.value(),
                                         config_.apiKeyEnvVar.value());
    }
    req.targetLanguage = targetLanguage.empty() ? primaryTargetLanguage()
                                                : std::string(targetLanguage);
    req.systemPrompt = config_.systemPrompt.value();
    req.promptTemplate = config_.promptTemplate.value();
    req.maxTokens = config_.maxTokens.value();
    req.temperature = static_cast<double>(config_.temperature.value()) / 100.0;
    req.topP = static_cast<double>(config_.topP.value()) / 100.0;
    req.enableLlamaCppSampling = config_.enableLlamaCppSampling.value();
    req.topK = config_.topK.value();
    req.repetitionPenalty =
        static_cast<double>(config_.repetitionPenalty.value()) / 100.0;
    req.stream = config_.stream.value();
    req.connectTimeoutMs = static_cast<long>(config_.connectTimeoutMs.value());
    req.timeoutMs = static_cast<long>(config_.timeoutMs.value());
    return req;
}

bool HyMtTranslateEngine::isAutoTranslateActive(InputContext *ic) const {
    if (!ic) {
        return false;
    }
    const auto *state = ic->propertyFor(&stateFactory_);
    return state && state->autoTranslateActive;
}

bool HyMtTranslateEngine::isKeyboardInputMethod(InputContext *ic) const {
    if (!ic) {
        return false;
    }
    const InputMethodEntry *entry = instance_->inputMethodEntry(ic);
    if (!entry) {
        return false;
    }
    return entry->addon() == "keyboard" ||
           entry->uniqueName().starts_with("keyboard-");
}

std::optional<std::string>
HyMtTranslateEngine::currentCandidateText(InputContext *ic) {
    if (!ic) {
        return std::nullopt;
    }
    auto candList = ic->inputPanel().candidateList();
    if (!candList || candList->empty()) {
        return std::nullopt;
    }
    int idx = candList->cursorIndex();
    if (idx < 0 || idx >= candList->size()) {
        idx = 0;
    }
    std::string text = candList->candidate(idx).text().toString();
    if (text.empty()) {
        return std::nullopt;
    }
    return text;
}

bool HyMtTranslateEngine::isImComposing(InputContext *ic) {
    if (!ic) {
        return false;
    }
    const auto &panel = ic->inputPanel();
    const bool hasCands =
        panel.candidateList() && !panel.candidateList()->empty();
    return hasCands || !panel.preedit().empty() ||
           !panel.clientPreedit().empty();
}

std::string HyMtTranslateEngine::combinedSource(const HyMtContextState *state,
                                                InputContext *ic) {
    std::string source = state ? state->panel.sentenceBuffer : std::string();
    if (auto cand = currentCandidateText(ic)) {
        source.append(*cand);
    }
    return source;
}

void HyMtTranslateEngine::attachStatusAction(InputContext *ic) {
    if (!ic) {
        return;
    }
    ic->statusArea().addAction(StatusGroup::AfterInputMethod, &statusAction_);
    ic->statusArea().addAction(StatusGroup::AfterInputMethod,
                               &switchProviderAction_);
    ic->statusArea().addAction(StatusGroup::AfterInputMethod,
                               &testConnectionAction_);
}

void HyMtTranslateEngine::syncStatusAction(InputContext *ic) {
    const auto info = hymt::resolveTargetLanguage(primaryTargetLanguage());
    const std::string code(info.code);
    const std::string name(info.promptName);
    const std::string provider = currentProviderLabel();
    const std::string providerTag =
        config_.activeProvider.value() == ProviderSlot::Secondary ? "S" : "P";

    switchProviderAction_.setShortText("Provider: " + provider);
    switchProviderAction_.setLongText("Hy-MT2 Provider: " + provider +
                                      " (click to switch)");

    testConnectionAction_.setShortText("Test Connection");
    testConnectionAction_.setLongText("Hy-MT2: Test " + provider +
                                      " connection");

    auto applyForIc = [this, &code, &name, &provider,
                       &providerTag](InputContext *ctx) {
        const bool active = isAutoTranslateActive(ctx);
        statusAction_.setChecked(active);
        statusAction_.setShortText(code + " [" + providerTag + "]" +
                                   (active ? ": ON" : ": OFF"));
        statusAction_.setLongText("Hy-MT2 Translate (" + name + ", " +
                                  provider + "): " + (active ? "ON" : "OFF"));
        statusAction_.update(ctx);
        switchProviderAction_.update(ctx);
        testConnectionAction_.update(ctx);
    };
    if (ic) {
        applyForIc(ic);
        return;
    }
    InputContext *focused = nullptr;
    instance_->inputContextManager().foreach ([&](InputContext *ctx) {
        if (ctx->hasFocus()) {
            focused = ctx;
        } else {
            applyForIc(ctx);
        }
        return true;
    });
    if (focused) {
        applyForIc(focused);
    } else {
        const bool active = config_.autoTranslate.value();
        statusAction_.setChecked(active);
        statusAction_.setShortText(code + " [" + providerTag + "]" +
                                   (active ? ": ON" : ": OFF"));
        statusAction_.setLongText("Hy-MT2 Translate (" + name + ", " +
                                  provider + "): " + (active ? "ON" : "OFF"));
    }
}

void HyMtTranslateEngine::toggleAutoTranslate(InputContext *ic,
                                              bool showToast) {
    if (!ic) {
        return;
    }
    auto *state = ic->propertyFor(&stateFactory_);
    if (!state) {
        return;
    }

    const bool active = !state->autoTranslateActive;
    state->autoTranslateActive = active;
    ic->updateProperty(&stateFactory_);

    if (config_.rememberMode.value()) {
        config_.autoTranslate.setValue(active);
        safeSaveAsIni(config_, StandardPathsType::PkgConfig, kConfigFile);
    }
    syncStatusAction();
    if (!ic->hasFocus()) {
        syncStatusAction(ic);
    }

    if (showToast) {
        const auto info = hymt::resolveTargetLanguage(primaryTargetLanguage());
        const std::string code(info.code);
        const std::string msg =
            active ? ("Hy-MT2 " + code + ": ON (Enter: " + code +
                      ", Shift+Enter: Raw, Esc: Clear)")
                   : ("Hy-MT2 " + code + ": OFF");
        instance_->showCustomInputMethodInformation(ic, msg);
    }

    if (!active) {
        if (!state->panel.sentenceBuffer.empty()) {
            // Flush buffered text as-is when turning the mode off.
            commitTextBypass(ic, state->panel.sentenceBuffer, false);
        } else {
            state->cancelPreview();
            updatePanelDisplay(ic, "", "", false, isImComposing(ic));
        }
    } else {
        refreshBufferPanel(ic, state, isImComposing(ic));
    }
}

void HyMtTranslateEngine::cycleTargetLanguage(InputContext *ic) {
    const std::string_view nextId =
        hymt::nextTargetLanguageId(primaryTargetLanguage());
    RawConfig raw;
    raw = std::string(nextId);
    TargetLanguage nextLang = config_.targetLanguage.value();
    if (unmarshallOption(nextLang, raw, false)) {
        config_.targetLanguage.setValue(nextLang);
        safeSaveAsIni(config_, StandardPathsType::PkgConfig, kConfigFile);
    }
    lastLoadedReqCfg_ = currentRequestConfig();
    cancelActiveTasks();
    syncStatusAction();

    const auto info = hymt::resolveTargetLanguage(primaryTargetLanguage());
    if (ic) {
        instance_->showCustomInputMethodInformation(
            ic, "Hy-MT2 Target: " + std::string(info.code) + " (" +
                    std::string(info.promptName) + ")");
        if (auto *state = ic->propertyFor(&stateFactory_)) {
            state->pauseForFocusOut();
            if (state->autoTranslateActive) {
                refreshBufferPanel(ic, state, true);
            } else {
                updatePanelDisplay(ic, "", "", false, isImComposing(ic));
            }
        }
    }
}

void HyMtTranslateEngine::writePanelText(
    InputContext *ic, std::string_view curUp, std::string_view nextUp,
    std::string_view curDown, std::string_view nextDown, bool flushUi) {
    if (!ic) {
        return;
    }
    if (nextUp != curUp) {
        ic->inputPanel().setAuxUp(Text(std::string(nextUp)));
    }
    if (nextDown != curDown) {
        ic->inputPanel().setAuxDown(Text(std::string(nextDown)));
    }
    if (flushUi) {
        updatingPanel_ = true;
        ic->updateUserInterface(UserInterfaceComponent::InputPanel, true);
        updatingPanel_ = false;
    }
}

void HyMtTranslateEngine::switchProvider(InputContext *ic) {
    const ProviderSlot nextSlot =
        config_.activeProvider.value() == ProviderSlot::Primary
            ? ProviderSlot::Secondary
            : ProviderSlot::Primary;
    config_.activeProvider.setValue(nextSlot);
    safeSaveAsIni(config_, StandardPathsType::PkgConfig, kConfigFile);
    const auto reqCfg = currentRequestConfig();
    lastLoadedReqCfg_ = reqCfg;
    cancelActiveTasks();
    syncStatusAction();

    const std::string provider = currentProviderLabel();
    std::string toast = "Hy-MT2 Provider: " + provider;
    if (!reqCfg.model.empty()) {
        toast += " (" + reqCfg.model + ")";
    }
    if (ic) {
        instance_->showCustomInputMethodInformation(ic, toast);
        if (auto *state = ic->propertyFor(&stateFactory_)) {
            state->pauseForFocusOut();
            if (state->autoTranslateActive) {
                refreshBufferPanel(ic, state, true);
            } else {
                updatePanelDisplay(ic, "", "", false, isImComposing(ic));
            }
        }
    }
}

void HyMtTranslateEngine::retranslateCurrent(InputContext *ic,
                                             HyMtContextState *state,
                                             const std::string &source) {
    if (!ic || !state || source.empty()) {
        return;
    }
    const auto target = effectiveTargetFor(source);
    cache_.erase(hymt::makeCacheKey(currentRequestConfig(target.id), source));
    cancelActiveTasks();
    state->stopDebounce();
    if (state->autoTranslateActive) {
        state->panel.pendingCommitSource.clear();
        state->panel.beginPreview(source, "...");
        applyPanelState(ic, state, true);
        enqueueTranslation(ic, source, std::string(target.id), false);
    } else {
        triggerCommitTranslation(ic, state, source);
    }
}

void HyMtTranslateEngine::updatePanelDisplay(InputContext *ic,
                                             std::string_view buffer,
                                             std::string_view preview,
                                             bool showBufferHints, bool flushUi,
                                             std::string_view targetLanguage) {
    if (!ic) {
        return;
    }
    const std::string resolvedTarget = targetLanguage.empty()
                                           ? primaryTargetLanguage()
                                           : std::string(targetLanguage);
    const std::string curUp = ic->inputPanel().auxUp().toString();
    const std::string nextUp = hymt::formatAuxUpWithBuffer(curUp, buffer);
    const std::string curDown = ic->inputPanel().auxDown().toString();
    const std::string nextDown = hymt::formatAuxWithPreview(
        curDown, preview, resolvedTarget, showBufferHints);
    writePanelText(ic, curUp, nextUp, curDown, nextDown, flushUi);
}

void HyMtTranslateEngine::applyPanelState(InputContext *ic,
                                          const HyMtContextState *state,
                                          bool flushUi) {
    if (!ic || !state) {
        return;
    }
    std::string_view activeSource = state->panel.sentenceBuffer;
    if (!state->panel.pendingCommitSource.empty()) {
        activeSource = state->panel.pendingCommitSource;
    } else if (!state->panel.activePreviewSource.empty()) {
        activeSource = state->panel.activePreviewSource;
    }
    const auto target = effectiveTargetFor(activeSource);

    const std::string curUp = ic->inputPanel().auxUp().toString();
    const std::string curDown = ic->inputPanel().auxDown().toString();
    const auto rendered = state->panel.renderPanel(curUp, curDown, target.id,
                                                   state->autoTranslateActive);
    writePanelText(ic, curUp, rendered.auxUp, curDown, rendered.auxDown,
                   flushUi);
}

void HyMtTranslateEngine::refreshBufferPanel(InputContext *ic,
                                             HyMtContextState *state,
                                             bool flushUi) {
    if (!ic || !state) {
        return;
    }
    if (!state->panel.pendingCommitSource.empty()) {
        applyPanelState(ic, state, flushUi);
        return;
    }
    const std::string source = combinedSource(state, ic);
    if (source.empty() || !hymt::hasTranslatableText(source)) {
        state->cancelPreview();
        applyPanelState(ic, state, flushUi);
        return;
    }

    const auto target = effectiveTargetFor(source);
    const std::string cacheKey =
        hymt::makeCacheKey(currentRequestConfig(target.id), source);
    if (auto cached = cache_.get(cacheKey)) {
        state->stopDebounce();
        state->panel.beginPreview(source, *cached);
        applyPanelState(ic, state, flushUi);
        return;
    }

    if (state->panel.activePreviewSource != source) {
        state->panel.beginPreview(source, "...");
        applyPanelState(ic, state, flushUi);
        scheduleDebounce(ic, state, source);
    } else {
        applyPanelState(ic, state, flushUi);
    }
}

void HyMtTranslateEngine::commitTextBypass(InputContext *ic,
                                           const std::string &text,
                                           bool isTranslated,
                                           std::string_view targetLanguage) {
    if (!ic) {
        return;
    }
    std::string out = text;
    const std::string resolvedTarget = targetLanguage.empty()
                                           ? primaryTargetLanguage()
                                           : std::string(targetLanguage);
    const auto langInfo = hymt::resolveTargetLanguage(resolvedTarget);
    if (isTranslated && config_.appendSpace.value() && langInfo.usesSpaces &&
        !out.empty() && out.back() != ' ') {
        out.push_back(' ');
    }
    if (auto *state = ic->propertyFor(&stateFactory_)) {
        state->clearAll();
    }
    ic->reset();
    updatePanelDisplay(ic, "", "", false, true);
    bypassCommitFilter_ = true;
    ic->commitString(out);
    bypassCommitFilter_ = false;
}

void HyMtTranslateEngine::triggerCommitTranslation(InputContext *ic,
                                                   HyMtContextState *state,
                                                   const std::string &source) {
    const auto target = effectiveTargetFor(source);
    const std::string cacheKey =
        hymt::makeCacheKey(currentRequestConfig(target.id), source);
    if (auto cached = cache_.get(cacheKey)) {
        commitTextBypass(ic, *cached, true, target.id);
        return;
    }

    if (state) {
        state->stopDebounce();
        state->panel.beginCommit(source);
        applyPanelState(ic, state, true);
    } else {
        updatePanelDisplay(ic, "", "translating...", false, true, target.id);
    }
    enqueueTranslation(ic, source, std::string(target.id), true);
}

void HyMtTranslateEngine::cancelActiveTasks() {
    std::lock_guard<std::mutex> lock(taskMutex_);
    scheduler_.clearPending();
    scheduler_.cancelActive();
}

void HyMtTranslateEngine::workerLoop() {
    hymt::HttpTranslator http;
    while (true) {
        std::optional<TaskScheduler::Task> task;
        std::optional<PendingProbe> probe;
        {
            std::unique_lock<std::mutex> lock(taskMutex_);
            taskCv_.wait(lock, [this]() {
                return stopping_ || scheduler_.hasPending() ||
                       pendingProbe_.has_value();
            });
            if (stopping_) {
                return;
            }
            if (scheduler_.hasPending()) {
                task = scheduler_.beginNext();
            } else if (pendingProbe_.has_value()) {
                probe = std::move(*pendingProbe_);
                pendingProbe_.reset();
            }
        }

        if (probe.has_value()) {
            const auto probeShouldCancel = [this, gen = probe->generation]() {
                if (!alive_->load(std::memory_order_acquire)) {
                    return true;
                }
                if (gen !=
                    latestProbeGeneration_.load(std::memory_order_acquire)) {
                    return true;
                }
                return scheduler_.hasPendingCommit();
            };

            auto result =
                http.probeConnection(probe->reqCfg, probeShouldCancel);
            if (!alive_->load(std::memory_order_acquire) || result.cancelled) {
                continue;
            }

            auto aliveFlag = alive_;
            instance_->eventDispatcher().schedule(
                [this, aliveFlag = std::move(aliveFlag),
                 gen = probe->generation, icRef = std::move(probe->icRef),
                 providerLabel = std::move(probe->providerLabel),
                 result = std::move(result)]() mutable {
                    if (!aliveFlag->load(std::memory_order_acquire)) {
                        return;
                    }
                    handleProbeDone(gen, std::move(icRef), providerLabel,
                                    std::move(result));
                });
            continue;
        }

        if (!task.has_value()) {
            continue;
        }

        const auto shouldCancel = [this, generation = task->generation]() {
            if (!alive_->load(std::memory_order_acquire)) {
                return true;
            }
            if (scheduler_.isActiveCancelled()) {
                return true;
            }
            return !scheduler_.activeIsCommit() &&
                   generation != scheduler_.latestGeneration();
        };

        constexpr auto kPartialThrottle = std::chrono::milliseconds(50);
        bool hasDispatchedPartial = false;
        auto lastPartialDispatch = std::chrono::steady_clock::now();

        const auto onPartial = [this, &shouldCancel, &task,
                                &hasDispatchedPartial, &lastPartialDispatch,
                                kPartialThrottle](std::string_view partial) {
            if (shouldCancel()) {
                return;
            }
            const std::string display = hymt::trimWhitespace(partial);
            if (display.empty()) {
                return;
            }
            const auto nowTp = std::chrono::steady_clock::now();
            if (hasDispatchedPartial &&
                (nowTp - lastPartialDispatch) < kPartialThrottle) {
                return;
            }
            hasDispatchedPartial = true;
            lastPartialDispatch = nowTp;

            auto aliveFlag = alive_;
            instance_->eventDispatcher().scheduleWithContext(
                task->icRef,
                [this, aliveFlag = std::move(aliveFlag), gen = task->generation,
                 icRef = task->icRef, source = task->source,
                 partialText = display]() mutable {
                    if (!aliveFlag->load(std::memory_order_acquire)) {
                        return;
                    }
                    handleTranslationPartial(gen, std::move(icRef), source,
                                             partialText);
                });
        };

        auto result =
            http.translate(task->reqCfg, task->source, shouldCancel, onPartial);

        std::optional<TaskScheduler::Task> completed;
        {
            std::lock_guard<std::mutex> lock(taskMutex_);
            completed = scheduler_.finishActive(result.ok && !result.cancelled);
        }

        if (!alive_->load(std::memory_order_acquire)) {
            return;
        }
        if (!completed.has_value() ||
            (result.cancelled && !completed->commitOnDone)) {
            continue;
        }

        auto aliveFlag = alive_;
        instance_->eventDispatcher().scheduleWithContext(
            completed->icRef,
            [this, aliveFlag = std::move(aliveFlag),
             gen = completed->generation, icRef = completed->icRef,
             source = std::move(completed->source),
             reqCfg = std::move(completed->reqCfg), result = std::move(result),
             commitOnDone = completed->commitOnDone]() mutable {
                if (!aliveFlag->load(std::memory_order_acquire)) {
                    return;
                }
                handleTranslationDone(gen, std::move(icRef), source,
                                      std::move(reqCfg), std::move(result),
                                      commitOnDone);
            });
    }
}

void HyMtTranslateEngine::enqueueConnectionProbe(InputContext *ic) {
    PendingProbe probe;
    if (ic) {
        probe.icRef = ic->watch();
    }
    probe.reqCfg = currentRequestConfig();
    probe.providerLabel = currentProviderLabel();
    probe.generation =
        latestProbeGeneration_.fetch_add(1, std::memory_order_acq_rel) + 1;

    {
        std::lock_guard<std::mutex> lock(taskMutex_);
        pendingProbe_ = std::move(probe);
    }
    taskCv_.notify_one();
}

void HyMtTranslateEngine::handleProbeDone(
    uint64_t generation, TrackableObjectReference<InputContext> icRef,
    const std::string &providerLabel, hymt::TranslationResult result) {
    if (generation != latestProbeGeneration_.load(std::memory_order_acquire)) {
        return;
    }
    InputContext *ic = icRef.get();
    if (!ic) {
        ic = instance_->lastFocusedInputContext();
    }
    if (!ic) {
        return;
    }
    instance_->showCustomInputMethodInformation(
        ic, hymt::formatProbeStatus(result, providerLabel));
}

void HyMtTranslateEngine::enqueueTranslation(InputContext *ic,
                                             const std::string &source,
                                             std::string targetLanguage,
                                             bool commitOnDone) {
    if (!ic || source.empty()) {
        return;
    }

    bool queued = false;
    {
        std::lock_guard<std::mutex> lock(taskMutex_);
        queued = scheduler_.enqueue(ic->watch(), source,
                                    currentRequestConfig(targetLanguage),
                                    commitOnDone);
    }
    if (queued) {
        taskCv_.notify_one();
    }
}

void HyMtTranslateEngine::handleTranslationPartial(
    uint64_t generation, TrackableObjectReference<InputContext> icRef,
    const std::string &source, const std::string &partial) {
    InputContext *ic = icRef.get();
    if (!ic || !ic->hasFocus()) {
        return;
    }
    if (generation != scheduler_.latestGeneration()) {
        return;
    }
    auto *state = ic->propertyFor(&stateFactory_);
    if (!state) {
        return;
    }
    if (!state->autoTranslateActive &&
        state->panel.pendingCommitSource != source) {
        return;
    }
    if (combinedSource(state, ic) != source) {
        return;
    }
    state->panel.setPreviewResult(source, partial);
    applyPanelState(ic, state, true);
}

void HyMtTranslateEngine::handleTranslationDone(
    uint64_t generation, TrackableObjectReference<InputContext> icRef,
    const std::string &source, hymt::RequestConfig reqCfg,
    hymt::TranslationResult result, bool commitOnDone) {
    InputContext *ic = icRef.get();
    if (!ic) {
        return;
    }

    const auto expectedTarget = effectiveTargetFor(source);
    const bool configMatches = hymt::sameTranslationParams(
        reqCfg, currentRequestConfig(expectedTarget.id));
    if (result.ok && !result.cancelled && configMatches) {
        cache_.put(hymt::makeCacheKey(reqCfg, source), result.text);
    } else if (!result.ok) {
        FCITX_WARN() << "Hy-MT2 translation failed: " << result.error;
    }

    if (!ic->hasFocus()) {
        return;
    }

    if (!configMatches) {
        return;
    }

    const bool authFailed =
        (result.httpStatus == 401 || result.httpStatus == 403);
    auto *state = ic->propertyFor(&stateFactory_);
    if (commitOnDone) {
        if (!state || state->panel.pendingCommitSource != source) {
            return;
        }
        if (result.ok) {
            state->panel.pendingCommitSource.clear();
            commitTextBypass(ic, result.text, true, reqCfg.targetLanguage);
        } else {
            const bool hasBuffer = !state->panel.sentenceBuffer.empty();
            const std::string errText =
                authFailed ? "(auth failed)"
                           : hymt::formatCommitError(result, hasBuffer);
            state->panel.setCommitFailure(errText);
            updatePanelDisplay(ic, state->panel.sentenceBuffer, errText,
                               state->panel.shouldShowBufferHints(), true,
                               reqCfg.targetLanguage);
        }
        return;
    }

    if (generation != scheduler_.latestGeneration()) {
        return;
    }
    if (!state || !state->autoTranslateActive) {
        return;
    }
    if (combinedSource(state, ic) != source) {
        return;
    }

    const bool hasBuffer = !state->panel.sentenceBuffer.empty();
    const std::string nextStatus =
        result.ok ? result.text
                  : (authFailed ? "(auth failed)"
                                : hymt::formatPreviewError(result, hasBuffer));
    state->panel.setPreviewResult(source, nextStatus);
    applyPanelState(ic, state, true);
}

void HyMtTranslateEngine::scheduleDebounce(InputContext *ic,
                                           HyMtContextState *state,
                                           const std::string &source) {
    const int delayMs = config_.debounceMs.value();
    if (delayMs <= 0) {
        const auto target = effectiveTargetFor(source);
        enqueueTranslation(ic, source, std::string(target.id), false);
        return;
    }

    const uint64_t targetTime =
        now(CLOCK_MONOTONIC) + static_cast<uint64_t>(delayMs) * 1000ULL;
    auto icRef = ic->watch();
    auto aliveFlag = alive_;

    if (!state->debounceTimer) {
        state->debounceTimer = instance_->eventLoop().addTimeEvent(
            CLOCK_MONOTONIC, targetTime, 0,
            [this, aliveFlag = std::move(aliveFlag), icRef](EventSourceTime *,
                                                            uint64_t) {
                if (!aliveFlag->load(std::memory_order_acquire)) {
                    return false;
                }
                InputContext *targetIc = icRef.get();
                if (!targetIc || !targetIc->hasFocus()) {
                    return false;
                }
                auto *ctxState = targetIc->propertyFor(&stateFactory_);
                if (!ctxState || !ctxState->autoTranslateActive ||
                    ctxState->panel.activePreviewSource.empty() ||
                    !ctxState->panel.pendingCommitSource.empty()) {
                    return false;
                }
                const std::string cur = combinedSource(ctxState, targetIc);
                const auto target = effectiveTargetFor(cur);
                const std::string cacheKey =
                    hymt::makeCacheKey(currentRequestConfig(target.id), cur);
                if (cur == ctxState->panel.activePreviewSource &&
                    !cache_.get(cacheKey).has_value()) {
                    enqueueTranslation(targetIc, cur, std::string(target.id),
                                       false);
                }
                return false;
            });
        state->debounceTimer->setOneShot();
    } else {
        state->debounceTimer->setTime(targetTime);
        state->debounceTimer->setOneShot();
        state->debounceTimer->setEnabled(true);
    }
}

void HyMtTranslateEngine::onKeyEvent(KeyEvent &event) {
    if (event.isRelease()) {
        return;
    }
    InputContext *ic = event.inputContext();
    if (!ic) {
        return;
    }
    auto *state = ic->propertyFor(&stateFactory_);
    if (!state) {
        return;
    }

    if (matchesKeyList(event, config_.toggleKey.value())) {
        toggleAutoTranslate(ic, true);
        event.filterAndAccept();
        return;
    }

    if (matchesKeyList(event, config_.cycleTargetKey.value())) {
        cycleTargetLanguage(ic);
        event.filterAndAccept();
        return;
    }

    if (matchesKeyList(event, config_.switchProviderKey.value())) {
        switchProvider(ic);
        event.filterAndAccept();
        return;
    }

    if (matchesKeyList(event, config_.retranslateKey.value())) {
        const std::string source = combinedSource(state, ic);
        if (source.empty() || !hymt::hasTranslatableText(source)) {
            return;
        }
        event.filterAndAccept();
        retranslateCurrent(ic, state, source);
        return;
    }

    if (matchesKeyList(event, config_.translateKey.value())) {
        const std::string source = combinedSource(state, ic);
        if (source.empty() || !hymt::hasTranslatableText(source)) {
            return;
        }
        event.filterAndAccept();
        triggerCommitTranslation(ic, state, source);
        return;
    }

    if (!event.key().isModifier() && state->panel.cancelCommit()) {
        cancelActiveTasks();
        if (state->autoTranslateActive &&
            !state->panel.sentenceBuffer.empty()) {
            refreshBufferPanel(ic, state, true);
        } else {
            updatePanelDisplay(ic, "", "", false, true);
        }
    }

    // When AutoTranslate is ON and a phrase buffer is already held
    // (between words, after an IM committed a word or on a keyboard layout),
    // let Return/Backspace/Escape/Space drive the buffer without interfering
    // with an active composing IM.
    if (state->autoTranslateActive && !state->panel.sentenceBuffer.empty() &&
        !isImComposing(ic)) {
        const Key norm = event.key().normalize();
        if (norm.check(Key(FcitxKey_Return)) ||
            norm.check(Key(FcitxKey_KP_Enter))) {
            event.filterAndAccept();
            if (hymt::hasTranslatableText(state->panel.sentenceBuffer)) {
                triggerCommitTranslation(ic, state,
                                         state->panel.sentenceBuffer);
            } else {
                commitTextBypass(ic, state->panel.sentenceBuffer, false);
            }
            return;
        }
        if (norm.check(Key(FcitxKey_Return, KeyState::Shift)) ||
            norm.check(Key(FcitxKey_KP_Enter, KeyState::Shift))) {
            event.filterAndAccept();
            commitTextBypass(ic, state->panel.sentenceBuffer, false);
            return;
        }
        if (norm.check(Key(FcitxKey_BackSpace))) {
            event.filterAndAccept();
            hymt::popLastUtf8Char(state->panel.sentenceBuffer);
            state->panel.pendingCommitSource.clear();
            refreshBufferPanel(ic, state, true);
            return;
        }
        if (norm.check(Key(FcitxKey_Escape))) {
            event.filterAndAccept();
            cancelActiveTasks();
            state->clearAll();
            updatePanelDisplay(ic, "", "", false, true);
            return;
        }
        if (norm.check(Key(FcitxKey_space))) {
            event.filterAndAccept();
            state->panel.sentenceBuffer.push_back(' ');
            refreshBufferPanel(ic, state, true);
            return;
        }
    }

    // On keyboard-layout input methods (e.g. keyboard-us), capture printable
    // UTF-8 key events into the phrase buffer when live translation is active,
    // without interfering with application shortcuts or composing IMs.
    if (state->autoTranslateActive && !isImComposing(ic) &&
        isKeyboardInputMethod(ic) && !event.key().isModifier()) {
        const KeyStates mods = event.key().states();
        const bool hasShortcutMod = mods.testAny(
            KeyStates{KeyState::Ctrl, KeyState::Alt, KeyState::Super});
        if (!hasShortcutMod) {
            const std::string utf8 = Key::keySymToUTF8(event.key().sym());
            const bool isPrintable =
                !utf8.empty() &&
                !(utf8.size() == 1 &&
                  (static_cast<unsigned char>(utf8[0]) < 0x20 ||
                   static_cast<unsigned char>(utf8[0]) == 0x7F));
            if (isPrintable &&
                hymt::shouldBufferCommit(state->panel.sentenceBuffer, utf8)) {
                event.filterAndAccept();
                state->panel.sentenceBuffer.append(utf8);
                refreshBufferPanel(ic, state, true);
                return;
            }
        }
    }
}

void HyMtTranslateEngine::onUpdateUI(InputContextUpdateUIEvent &event) {
    if (updatingPanel_ ||
        event.component() != UserInterfaceComponent::InputPanel) {
        return;
    }

    InputContext *ic = event.inputContext();
    if (!ic) {
        return;
    }
    auto *state = ic->propertyFor(&stateFactory_);
    if (!state) {
        return;
    }

    if (!state->autoTranslateActive) {
        if (state->panel.pendingCommitSource.empty()) {
            state->cancelPreview();
        }
        applyPanelState(ic, state, false);
        return;
    }

    refreshBufferPanel(ic, state, false);
}

void HyMtTranslateEngine::onCommitFilter(InputContext *ic, std::string &orig) {
    if (bypassCommitFilter_ || !ic) {
        return;
    }
    auto *state = ic->propertyFor(&stateFactory_);
    if (!state || !state->autoTranslateActive) {
        return;
    }

    // Hold committed text inside the per-IC buffer so phrase-by-phrase typing
    // assembles one coherent sentence before translating.
    if (!hymt::shouldBufferCommit(state->panel.sentenceBuffer, orig)) {
        return;
    }

    state->panel.sentenceBuffer.append(orig);
    orig.clear();

    auto icRef = ic->watch();
    auto aliveFlag = alive_;
    instance_->eventDispatcher().scheduleWithContext(
        icRef, [this, aliveFlag = std::move(aliveFlag), icRef]() {
            if (!aliveFlag->load(std::memory_order_acquire)) {
                return;
            }
            InputContext *targetIc = icRef.get();
            if (!targetIc) {
                return;
            }
            if (auto *ctxState = targetIc->propertyFor(&stateFactory_);
                ctxState && ctxState->autoTranslateActive) {
                refreshBufferPanel(targetIc, ctxState, true);
            }
        });
}

} // namespace fcitx

FCITX_ADDON_FACTORY(fcitx::HyMtTranslateFactory)
