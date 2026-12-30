#pragma once

#include "translator.h"

#include <fcitx-config/configuration.h>
#include <fcitx-config/enum.h>
#include <fcitx-config/option.h>
#include <fcitx-utils/eventloopinterface.h>
#include <fcitx-utils/handlertable.h>
#include <fcitx-utils/key.h>
#include <fcitx-utils/signals.h>
#include <fcitx-utils/trackableobject.h>
#include <fcitx/action.h>
#include <fcitx/addonfactory.h>
#include <fcitx/addoninstance.h>
#include <fcitx/addonmanager.h>
#include <fcitx/inputcontextproperty.h>
#include <fcitx/instance.h>

#include <atomic>
#include <condition_variable>
#include <cstdint>
#include <memory>
#include <mutex>
#include <optional>
#include <string>
#include <thread>
#include <vector>

namespace fcitx {

FCITX_CONFIG_ENUM(TargetLanguage, English, Japanese, Korean, French, German,
                  Spanish, Russian, SimplifiedChinese, TraditionalChinese);

FCITX_CONFIG_ENUM(ProviderSlot, Primary, Secondary);

FCITX_CONFIGURATION(
    SecondaryProviderConfig,
    Option<std::string> endpoint{this, "SecondaryEndpoint",
                                 "Secondary translation server address", ""};
    Option<std::string> model{this, "SecondaryModel",
                              "Secondary translation model name", ""};
    Option<std::string> apiKey{
        this, "SecondaryApiKey",
        "Secondary API key for Bearer authentication (optional)", ""};
    Option<std::string> apiKeyEnvVar{
        this, "SecondaryApiKeyEnvVar",
        "Secondary environment variable name containing API key (used when "
        "SecondaryApiKey is empty)",
        ""};);

FCITX_CONFIGURATION(
    HyMtTranslateConfig,
    Option<ProviderSlot> activeProvider{this, "ActiveProvider",
                                        "Active provider profile",
                                        ProviderSlot::Primary};
    Option<std::string> endpoint{this, "Endpoint", "Translation server address",
                                 "http://127.0.0.1:11435/v1/chat/completions"};
    Option<std::string> model{this, "Model", "Translation model name",
                              "hy-mt2-1.8b"};
    Option<TargetLanguage> targetLanguage{this, "TargetLanguage",
                                          "Target translation language",
                                          TargetLanguage::English};
    Option<TargetLanguage> secondTargetLanguage{
        this, "SecondTargetLanguage",
        "Fallback target language when input matches TargetLanguage",
        TargetLanguage::SimplifiedChinese};
    Option<bool> autoDirection{
        this, "AutoDirection",
        "Automatically route input matching TargetLanguage to "
        "SecondTargetLanguage",
        true};
    Option<std::string> apiKey{
        this, "ApiKey", "API key for Bearer authentication (optional)", ""};
    Option<std::string> apiKeyEnvVar{this, "ApiKeyEnvVar",
                                     "Environment variable name containing API "
                                     "key (used when ApiKey is empty)",
                                     ""};
    Option<SecondaryProviderConfig> secondary{this, "Secondary",
                                              "Secondary provider profile"};
    Option<std::string> systemPrompt{
        this, "SystemPrompt", "Optional system prompt prepended to requests",
        ""};
    Option<std::string> promptTemplate{
        this, "PromptTemplate",
        "User prompt template ({target_lang} and {text} placeholders)",
        std::string(hymt::kDefaultPromptTemplate)};
    Option<int, IntConstrain> maxTokens{this, "MaxTokens",
                                        "Maximum output tokens", 512,
                                        IntConstrain(64, 4096)};
    Option<int, IntConstrain> temperature{
        this, "Temperature", "Sampling temperature (percent, 70 = 0.70)", 70,
        IntConstrain(0, 200)};
    Option<int, IntConstrain> topP{
        this, "TopP", "Nucleus sampling top-p (percent, 60 = 0.60)", 60,
        IntConstrain(0, 100)};
    Option<bool> enableLlamaCppSampling{
        this, "EnableLlamaCppSampling",
        "Include llama.cpp top_k and repetition_penalty fields", false};
    Option<int, IntConstrain> topK{this, "TopK",
                                   "llama.cpp top-k sampling (when enabled)",
                                   20, IntConstrain(0, 200)};
    Option<int, IntConstrain> repetitionPenalty{
        this, "RepetitionPenalty",
        "llama.cpp repetition penalty (percent, 105 = 1.05)", 105,
        IntConstrain(100, 200)};
    Option<bool> stream{
        this, "Stream",
        "Stream partial translations via Server-Sent Events (SSE)", true};
    Option<bool> autoTranslate{this, "AutoTranslate",
                               "Start with live sentence translation enabled",
                               false};
    Option<bool> rememberMode{this, "RememberMode",
                              "Remember live translation mode across restarts",
                              false};
    Option<KeyList> toggleKey{this,
                              "ToggleKey",
                              "Toggle live translation (Enter: translate, "
                              "Shift+Enter: raw, Esc: clear)",
                              {Key("Control+Alt+Shift+T")}};
    Option<KeyList> cycleTargetKey{this,
                                   "CycleTargetKey",
                                   "Switch target translation language",
                                   {Key("Control+Alt+Shift+L")}};
    Option<KeyList> switchProviderKey{
        this,
        "SwitchProviderKey",
        "Switch between Primary and Secondary provider",
        {Key("Control+Alt+Shift+P")}};
    Option<KeyList> retranslateKey{this,
                                   "RetranslateKey",
                                   "Evict cache and re-translate current text",
                                   {Key("Control+Alt+Shift+R")}};
    Option<KeyList> translateKey{this,
                                 "TranslateKey",
                                 "Translate current text immediately",
                                 {Key("Control+T")}};
    Option<int, IntConstrain> debounceMs{this, "DebounceMs",
                                         "Live preview delay after typing (ms)",
                                         220, IntConstrain(0, 2000)};
    Option<int, IntConstrain> connectTimeoutMs{
        this, "ConnectTimeoutMs", "Server connection wait time (ms)", 1000,
        IntConstrain(100, 5000)};
    Option<int, IntConstrain> timeoutMs{this, "TimeoutMs",
                                        "Maximum translation wait time (ms)",
                                        5000, IntConstrain(500, 30000)};
    Option<bool> appendSpace{
        this, "AppendSpace",
        "Add a space after translated text (for space-separated languages)",
        false};);

class HyMtContextState : public InputContextProperty {
public:
    explicit HyMtContextState(bool initialAutoTranslate = false)
        : autoTranslateActive(initialAutoTranslate) {}

    bool autoTranslateActive = false;
    hymt::PanelState panel;
    std::unique_ptr<EventSourceTime> debounceTimer;

    bool needCopy() const override { return true; }

    void copyTo(InputContextProperty *other) override {
        if (other) {
            static_cast<HyMtContextState *>(other)->autoTranslateActive =
                autoTranslateActive;
        }
    }

    void stopDebounce() {
        if (debounceTimer) {
            debounceTimer->setEnabled(false);
        }
    }

    void cancelPreview() {
        panel.cancelPreview();
        stopDebounce();
    }

    void pauseForFocusOut() {
        panel.clearTransient();
        stopDebounce();
    }

    void clearAll() {
        panel.clearAll();
        stopDebounce();
    }
};

class HyMtTranslateEngine final : public AddonInstance {
public:
    explicit HyMtTranslateEngine(Instance *instance);
    ~HyMtTranslateEngine() override;

    void reloadConfig() override;
    const Configuration *getConfig() const override { return &config_; }
    void setConfig(const RawConfig &config) override;

private:
    using TaskScheduler =
        hymt::TranslationScheduler<TrackableObjectReference<InputContext>>;

    struct PendingProbe {
        TrackableObjectReference<InputContext> icRef;
        hymt::RequestConfig reqCfg;
        std::string providerLabel;
        uint64_t generation = 0;
    };

    void workerLoop();
    void cancelActiveTasks();
    void enqueueTranslation(InputContext *ic, const std::string &source,
                            std::string targetLanguage, bool commitOnDone);
    void enqueueConnectionProbe(InputContext *ic);
    void handleProbeDone(uint64_t generation,
                         TrackableObjectReference<InputContext> icRef,
                         const std::string &providerLabel,
                         hymt::TranslationResult result);
    void handleTranslationPartial(uint64_t generation,
                                  TrackableObjectReference<InputContext> icRef,
                                  const std::string &source,
                                  const std::string &partial);
    void handleTranslationDone(uint64_t generation,
                               TrackableObjectReference<InputContext> icRef,
                               const std::string &source,
                               hymt::RequestConfig reqCfg,
                               hymt::TranslationResult result,
                               bool commitOnDone);

    void onKeyEvent(KeyEvent &event);
    void onUpdateUI(InputContextUpdateUIEvent &event);
    void onCommitFilter(InputContext *ic, std::string &orig);

    std::string primaryTargetLanguage() const;
    std::string secondTargetLanguage() const;
    hymt::TargetLanguageInfo effectiveTargetFor(std::string_view source) const;
    std::string currentProviderLabel() const;
    hymt::RequestConfig
    currentRequestConfig(std::string_view targetLanguage = {}) const;
    bool isAutoTranslateActive(InputContext *ic) const;
    bool isKeyboardInputMethod(InputContext *ic) const;
    static std::optional<std::string> currentCandidateText(InputContext *ic);
    static bool isImComposing(InputContext *ic);
    static std::string combinedSource(const HyMtContextState *state,
                                      InputContext *ic);

    void attachStatusAction(InputContext *ic);
    void syncStatusAction(InputContext *ic = nullptr);
    void toggleAutoTranslate(InputContext *ic, bool showToast);
    void cycleTargetLanguage(InputContext *ic);
    void switchProvider(InputContext *ic);
    void retranslateCurrent(InputContext *ic, HyMtContextState *state,
                            const std::string &source);

    void writePanelText(InputContext *ic, std::string_view curUp,
                        std::string_view nextUp, std::string_view curDown,
                        std::string_view nextDown, bool flushUi);
    void updatePanelDisplay(InputContext *ic, std::string_view buffer,
                            std::string_view preview, bool showBufferHints,
                            bool flushUi, std::string_view targetLanguage = {});
    void applyPanelState(InputContext *ic, const HyMtContextState *state,
                         bool flushUi);
    void refreshBufferPanel(InputContext *ic, HyMtContextState *state,
                            bool flushUi);
    void commitTextBypass(InputContext *ic, const std::string &text,
                          bool isTranslated,
                          std::string_view targetLanguage = {});
    void triggerCommitTranslation(InputContext *ic, HyMtContextState *state,
                                  const std::string &source);
    void scheduleDebounce(InputContext *ic, HyMtContextState *state,
                          const std::string &source);

    Instance *instance_;
    HyMtTranslateConfig config_;
    FactoryFor<HyMtContextState> stateFactory_;
    hymt::TranslationCache cache_;

    SimpleAction statusAction_;
    ScopedConnection statusActionConn_;
    SimpleAction switchProviderAction_;
    ScopedConnection switchProviderActionConn_;
    SimpleAction testConnectionAction_;
    ScopedConnection testConnectionActionConn_;

    std::vector<std::unique_ptr<HandlerTableEntry<EventHandler>>>
        eventWatchers_;
    ScopedConnection commitFilterConn_;

    std::shared_ptr<std::atomic<bool>> alive_;
    std::optional<hymt::RequestConfig> lastLoadedReqCfg_;
    bool updatingPanel_ = false;
    bool bypassCommitFilter_ = false;

    std::mutex taskMutex_;
    std::condition_variable taskCv_;
    TaskScheduler scheduler_;
    std::optional<PendingProbe> pendingProbe_;
    std::atomic<uint64_t> latestProbeGeneration_{0};
    bool stopping_ = false;
    std::thread workerThread_;
};

class HyMtTranslateFactory final : public AddonFactory {
public:
    AddonInstance *create(AddonManager *manager) override {
        return new HyMtTranslateEngine(manager->instance());
    }
};

} // namespace fcitx
