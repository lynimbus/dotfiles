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
    : instance_(instance),
      stateFactory_([](InputContext &) { return new HyMtContextState(); }),
      cache_(256), alive_(std::make_shared<std::atomic<bool>>(true)) {
    instance_->inputContextManager().registerProperty("hymtTranslateState",
                                                      &stateFactory_);
    reloadConfig();
    autoTranslateActive_ =
        config_.rememberMode.value() && config_.autoTranslate.value();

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

    eventWatchers_.push_back(instance_->watchEvent(
        EventType::InputContextFocusIn, EventWatcherPhase::PostInputMethod,
        [this](Event &event) {
            auto &focusEvent = static_cast<FocusInEvent &>(event);
            if (auto *ic = focusEvent.inputContext()) {
                attachStatusAction(ic);
                syncStatusAction(ic);
            }
        }));

    eventWatchers_.push_back(instance_->watchEvent(
        EventType::InputContextSwitchInputMethod,
        EventWatcherPhase::PostInputMethod, [this](Event &event) {
            auto &switchEvent =
                static_cast<InputContextSwitchInputMethodEvent &>(event);
            if (auto *ic = switchEvent.inputContext()) {
                attachStatusAction(ic);
                syncStatusAction(ic);
            }
        }));

    eventWatchers_.push_back(instance_->watchEvent(
        EventType::InputContextReset, EventWatcherPhase::PostInputMethod,
        [this](Event &event) {
            auto &resetEvent = static_cast<ResetEvent &>(event);
            if (auto *ic = resetEvent.inputContext()) {
                bool hadActiveWork = false;
                if (auto *state = ic->propertyFor(&stateFactory_)) {
                    hadActiveWork = !state->panel.activePreviewSource.empty() ||
                                    !state->panel.pendingCommitSource.empty();
                    state->clearAll();
                }
                if (hadActiveWork) {
                    cancelActiveTasks();
                }
                updatePanelDisplay(ic, "", "", false, false);
            }
        }));

    eventWatchers_.push_back(instance_->watchEvent(
        EventType::InputContextFocusOut, EventWatcherPhase::PostInputMethod,
        [this](Event &event) {
            auto &focusEvent = static_cast<FocusOutEvent &>(event);
            if (auto *ic = focusEvent.inputContext()) {
                bool hadActiveWork = false;
                if (auto *state = ic->propertyFor(&stateFactory_)) {
                    hadActiveWork = !state->panel.activePreviewSource.empty() ||
                                    !state->panel.pendingCommitSource.empty();
                    state->clearAll();
                }
                if (hadActiveWork) {
                    cancelActiveTasks();
                }
                updatePanelDisplay(ic, "", "", false, false);
            }
        }));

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
    const auto prevCfg = currentRequestConfig();
    config_.load(config, true);
    safeSaveAsIni(config_, StandardPathsType::PkgConfig, kConfigFile);
    autoTranslateActive_ = config_.autoTranslate.value();
    const auto nextCfg = currentRequestConfig();
    const bool providerChanged = prevCfg.endpoint != nextCfg.endpoint ||
                                 prevCfg.model != nextCfg.model ||
                                 prevCfg.apiKey != nextCfg.apiKey;
    reloadConfig();
    if (providerChanged) {
        enqueueConnectionProbe(instance_->lastFocusedInputContext());
    }
}

std::string HyMtTranslateEngine::currentTargetLanguage() const {
    return TargetLanguageToString(config_.targetLanguage.value());
}

std::string HyMtTranslateEngine::currentProviderLabel() const {
    return ProviderSlotToString(config_.activeProvider.value());
}

hymt::RequestConfig HyMtTranslateEngine::currentRequestConfig() const {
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
    req.targetLanguage = currentTargetLanguage();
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

bool HyMtTranslateEngine::isChineseInputMethod(InputContext *ic) const {
    if (!ic) {
        return false;
    }
    const InputMethodEntry *entry = instance_->inputMethodEntry(ic);
    if (!entry) {
        return false;
    }
    return hymt::isChineseInputMethod(entry->languageCode(),
                                      entry->uniqueName());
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
    const auto info = hymt::resolveTargetLanguage(currentTargetLanguage());
    const std::string code(info.code);
    const std::string name(info.promptName);
    const std::string provider = currentProviderLabel();
    const std::string providerTag =
        config_.activeProvider.value() == ProviderSlot::Secondary ? "S" : "P";

    statusAction_.setChecked(autoTranslateActive_);
    statusAction_.setShortText(code + " [" + providerTag + "]" +
                               (autoTranslateActive_ ? ": ON" : ": OFF"));
    statusAction_.setLongText("Hy-MT2 Translate (" + name + ", " + provider +
                              "): " + (autoTranslateActive_ ? "ON" : "OFF"));

    switchProviderAction_.setShortText("Provider: " + provider);
    switchProviderAction_.setLongText("Hy-MT2 Provider: " + provider +
                                      " (click to switch)");

    testConnectionAction_.setShortText("Test Connection");
    testConnectionAction_.setLongText("Hy-MT2: Test " + provider +
                                      " connection");

    if (ic) {
        statusAction_.update(ic);
        switchProviderAction_.update(ic);
        testConnectionAction_.update(ic);
        return;
    }
    instance_->inputContextManager().foreach ([this](InputContext *ctx) {
        statusAction_.update(ctx);
        switchProviderAction_.update(ctx);
        testConnectionAction_.update(ctx);
        return true;
    });
}

void HyMtTranslateEngine::toggleAutoTranslate(InputContext *ic,
                                              bool showToast) {
    autoTranslateActive_ = !autoTranslateActive_;
    if (config_.rememberMode.value()) {
        config_.autoTranslate.setValue(autoTranslateActive_);
        safeSaveAsIni(config_, StandardPathsType::PkgConfig, kConfigFile);
    }
    syncStatusAction();

    if (showToast && ic) {
        const auto info = hymt::resolveTargetLanguage(currentTargetLanguage());
        const std::string code(info.code);
        const std::string msg =
            autoTranslateActive_ ? ("Hy-MT2 " + code + ": ON (Enter: " + code +
                                    ", Shift+Enter: ZH, Esc: Clear)")
                                 : ("Hy-MT2 " + code + ": OFF");
        instance_->showCustomInputMethodInformation(ic, msg);
    }

    if (!ic) {
        return;
    }
    auto *state = ic->propertyFor(&stateFactory_);
    if (!state) {
        return;
    }

    if (!autoTranslateActive_) {
        if (!state->panel.sentenceBuffer.empty()) {
            // Flush buffered Chinese as-is when turning the mode off.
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
        hymt::nextTargetLanguageId(currentTargetLanguage());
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

    const auto info = hymt::resolveTargetLanguage(currentTargetLanguage());
    if (ic) {
        instance_->showCustomInputMethodInformation(
            ic, "Hy-MT2 Target: " + std::string(info.code) + " (" +
                    std::string(info.promptName) + ")");
        if (auto *state = ic->propertyFor(&stateFactory_)) {
            state->stopDebounce();
            state->panel.activePreviewSource.clear();
            state->panel.pendingCommitSource.clear();
            state->panel.statusText.clear();
            if (autoTranslateActive_) {
                refreshBufferPanel(ic, state, true);
            } else {
                updatePanelDisplay(ic, "", "", false, isImComposing(ic));
            }
        }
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
            state->stopDebounce();
            state->panel.activePreviewSource.clear();
            state->panel.pendingCommitSource.clear();
            state->panel.statusText.clear();
            if (autoTranslateActive_) {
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
    cache_.erase(hymt::makeCacheKey(currentRequestConfig(), source));
    cancelActiveTasks();
    state->stopDebounce();
    if (autoTranslateActive_) {
        state->panel.pendingCommitSource.clear();
        state->panel.beginPreview(source, "...");
        applyPanelState(ic, state, true);
        enqueueTranslation(ic, source, false);
    } else {
        triggerCommitTranslation(ic, state, source);
    }
}

void HyMtTranslateEngine::updatePanelDisplay(InputContext *ic,
                                             std::string_view buffer,
                                             std::string_view preview,
                                             bool showBufferHints,
                                             bool flushUi) {
    if (!ic) {
        return;
    }
    const std::string curUp = ic->inputPanel().auxUp().toString();
    const std::string nextUp = hymt::formatAuxUpWithBuffer(curUp, buffer);
    if (nextUp != curUp) {
        ic->inputPanel().setAuxUp(Text(nextUp));
    }

    const std::string curDown = ic->inputPanel().auxDown().toString();
    const std::string nextDown = hymt::formatAuxWithPreview(
        curDown, preview, currentTargetLanguage(), showBufferHints);
    if (nextDown != curDown) {
        ic->inputPanel().setAuxDown(Text(nextDown));
    }

    if (flushUi) {
        updatingPanel_ = true;
        ic->updateUserInterface(UserInterfaceComponent::InputPanel, true);
        updatingPanel_ = false;
    }
}

void HyMtTranslateEngine::applyPanelState(InputContext *ic,
                                          const HyMtContextState *state,
                                          bool flushUi) {
    if (!ic || !state) {
        return;
    }
    const std::string curUp = ic->inputPanel().auxUp().toString();
    const std::string curDown = ic->inputPanel().auxDown().toString();
    const auto rendered = state->panel.renderPanel(
        curUp, curDown, currentTargetLanguage(), autoTranslateActive_);
    if (rendered.auxUp != curUp) {
        ic->inputPanel().setAuxUp(Text(rendered.auxUp));
    }
    if (rendered.auxDown != curDown) {
        ic->inputPanel().setAuxDown(Text(rendered.auxDown));
    }
    if (flushUi) {
        updatingPanel_ = true;
        ic->updateUserInterface(UserInterfaceComponent::InputPanel, true);
        updatingPanel_ = false;
    }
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
    if (source.empty() || !hymt::containsChinese(source)) {
        state->cancelPreview();
        applyPanelState(ic, state, flushUi);
        return;
    }

    const std::string cacheKey =
        hymt::makeCacheKey(currentRequestConfig(), source);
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
                                           bool isTranslated) {
    if (!ic) {
        return;
    }
    std::string out = text;
    const auto langInfo = hymt::resolveTargetLanguage(currentTargetLanguage());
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
    const std::string cacheKey =
        hymt::makeCacheKey(currentRequestConfig(), source);
    if (auto cached = cache_.get(cacheKey)) {
        commitTextBypass(ic, *cached, true);
        return;
    }

    if (state) {
        state->stopDebounce();
        state->panel.beginCommit(source);
        applyPanelState(ic, state, true);
    } else {
        updatePanelDisplay(ic, "", "translating...", false, true);
    }
    enqueueTranslation(ic, source, true);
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
                                             bool commitOnDone) {
    if (!ic || source.empty()) {
        return;
    }

    bool queued = false;
    {
        std::lock_guard<std::mutex> lock(taskMutex_);
        queued = scheduler_.enqueue(ic->watch(), source, currentRequestConfig(),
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
    if (!autoTranslateActive_ && state->panel.pendingCommitSource != source) {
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

    const bool configMatches =
        hymt::sameTranslationParams(reqCfg, currentRequestConfig());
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
            commitTextBypass(ic, result.text, true);
        } else {
            const bool hasBuffer = !state->panel.sentenceBuffer.empty();
            const std::string errText =
                authFailed ? "(auth failed)"
                           : hymt::formatCommitError(result, hasBuffer);
            state->panel.setCommitFailure(errText);
            updatePanelDisplay(ic, state->panel.sentenceBuffer, errText,
                               state->panel.shouldShowBufferHints(), true);
        }
        return;
    }

    if (generation != scheduler_.latestGeneration()) {
        return;
    }
    if (!autoTranslateActive_) {
        return;
    }
    if (combinedSource(state, ic) != source) {
        return;
    }

    const bool hasBuffer = state && !state->panel.sentenceBuffer.empty();
    const std::string nextStatus =
        result.ok ? result.text
                  : (authFailed ? "(auth failed)"
                                : hymt::formatPreviewError(result, hasBuffer));
    if (state) {
        state->panel.setPreviewResult(source, nextStatus);
        applyPanelState(ic, state, true);
    } else {
        updatePanelDisplay(ic, "", nextStatus, false, true);
    }
}

void HyMtTranslateEngine::scheduleDebounce(InputContext *ic,
                                           HyMtContextState *state,
                                           const std::string &source) {
    const int delayMs = config_.debounceMs.value();
    if (delayMs <= 0) {
        enqueueTranslation(ic, source, false);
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
                if (!targetIc || !targetIc->hasFocus() ||
                    !autoTranslateActive_) {
                    return false;
                }
                auto *ctxState = targetIc->propertyFor(&stateFactory_);
                if (!ctxState || ctxState->panel.activePreviewSource.empty() ||
                    !ctxState->panel.pendingCommitSource.empty()) {
                    return false;
                }
                const std::string cur = combinedSource(ctxState, targetIc);
                const std::string cacheKey =
                    hymt::makeCacheKey(currentRequestConfig(), cur);
                if (cur == ctxState->panel.activePreviewSource &&
                    !cache_.get(cacheKey).has_value()) {
                    enqueueTranslation(targetIc, cur, false);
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
        if (!isChineseInputMethod(ic) && state->panel.sentenceBuffer.empty()) {
            return;
        }
        toggleAutoTranslate(ic, true);
        event.filterAndAccept();
        return;
    }

    if (matchesKeyList(event, config_.cycleTargetKey.value())) {
        if (!isChineseInputMethod(ic) && state->panel.sentenceBuffer.empty()) {
            return;
        }
        cycleTargetLanguage(ic);
        event.filterAndAccept();
        return;
    }

    if (matchesKeyList(event, config_.switchProviderKey.value())) {
        if (!isChineseInputMethod(ic) && state->panel.sentenceBuffer.empty()) {
            return;
        }
        switchProvider(ic);
        event.filterAndAccept();
        return;
    }

    if (matchesKeyList(event, config_.retranslateKey.value())) {
        const std::string source = combinedSource(state, ic);
        if (source.empty() || !hymt::containsChinese(source)) {
            return;
        }
        event.filterAndAccept();
        retranslateCurrent(ic, state, source);
        return;
    }

    if (matchesKeyList(event, config_.translateKey.value())) {
        const std::string source = combinedSource(state, ic);
        if (source.empty() || !hymt::containsChinese(source)) {
            return;
        }
        event.filterAndAccept();
        triggerCommitTranslation(ic, state, source);
        return;
    }

    if (!event.key().isModifier() && state->panel.cancelCommit()) {
        cancelActiveTasks();
        if (autoTranslateActive_ && !state->panel.sentenceBuffer.empty()) {
            refreshBufferPanel(ic, state, true);
        } else {
            updatePanelDisplay(ic, "", "", false, true);
        }
    }

    // When AutoTranslate is ON and a Chinese phrase buffer is already held
    // (between words, after Rime committed a word), let Return/Backspace/Escape
    // drive the buffer without interfering with Rime while it is composing.
    if (autoTranslateActive_ && !state->panel.sentenceBuffer.empty() &&
        !isImComposing(ic)) {
        const Key norm = event.key().normalize();
        if (norm.check(Key(FcitxKey_Return)) ||
            norm.check(Key(FcitxKey_KP_Enter))) {
            event.filterAndAccept();
            if (hymt::containsChinese(state->panel.sentenceBuffer)) {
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

    if (!autoTranslateActive_) {
        if (state->panel.pendingCommitSource.empty()) {
            state->cancelPreview();
        }
        applyPanelState(ic, state, false);
        return;
    }

    refreshBufferPanel(ic, state, false);
}

void HyMtTranslateEngine::onCommitFilter(InputContext *ic, std::string &orig) {
    if (bypassCommitFilter_ || !autoTranslateActive_ || !ic) {
        return;
    }
    auto *state = ic->propertyFor(&stateFactory_);
    if (!state) {
        return;
    }
    if (!isChineseInputMethod(ic) && state->panel.sentenceBuffer.empty()) {
        return;
    }

    // Hold committed text (including leading English letters/words and
    // punctuation) inside the per-IC buffer so phrase-by-phrase typing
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
            if (!targetIc || !autoTranslateActive_) {
                return;
            }
            if (auto *ctxState = targetIc->propertyFor(&stateFactory_)) {
                refreshBufferPanel(targetIc, ctxState, true);
            }
        });
}

} // namespace fcitx

FCITX_ADDON_FACTORY(fcitx::HyMtTranslateFactory)
