#pragma once

#include <atomic>
#include <cstddef>
#include <cstdint>
#include <functional>
#include <list>
#include <optional>
#include <string>
#include <string_view>
#include <unordered_map>
#include <utility>

namespace hymt {

struct TargetLanguageInfo {
    std::string_view id;
    std::string_view code;
    std::string_view promptName;
    bool usesSpaces = true;
};

enum class TranslationErrorKind {
    None,
    Cancelled,
    Unreachable,
    Timeout,
    ServerLoading,
    HttpError,
    InvalidResponse,
};

inline constexpr std::string_view kDefaultPromptTemplate =
    "Translate the following text into {target_lang}. Note that you should "
    "only output the translated result without any additional explanation: "
    "{text}";

struct RequestConfig {
    std::string endpoint = "http://127.0.0.1:11435/v1/chat/completions";
    std::string model = "hy-mt2-1.8b";
    std::string targetLanguage = "English";
    std::string apiKey;
    std::string systemPrompt;
    std::string promptTemplate = std::string(kDefaultPromptTemplate);
    int maxTokens = 512;
    double temperature = 0.7;
    double topP = 0.6;
    bool enableLlamaCppSampling = false;
    int topK = 20;
    double repetitionPenalty = 1.05;
    bool stream = false;
    long connectTimeoutMs = 1000;
    long timeoutMs = 5000;
};

struct TranslationResult {
    bool ok = false;
    bool cancelled = false;
    TranslationErrorKind errorKind = TranslationErrorKind::None;
    long httpStatus = 0;
    std::string text;
    std::string error;
};

/// Resolve a target language identifier or code (defaults to English).
TargetLanguageInfo resolveTargetLanguage(std::string_view lang);

/// Return the next target language identifier in the rotation cycle.
std::string_view nextTargetLanguageId(std::string_view current);

/// Return true if two RequestConfigs share identical effective translation
/// parameters (endpoint, model, target language, credentials, stream, prompt,
/// token limit, and sampling settings).
bool sameTranslationParams(const RequestConfig &a, const RequestConfig &b);

/// Build a cache key scoped by target language, endpoint, model, and source
/// text.
std::string makeCacheKey(std::string_view targetLanguage,
                         std::string_view sourceText,
                         std::string_view endpoint = {},
                         std::string_view model = {});

/// Build a cache key scoped by the full effective RequestConfig and source
/// text.
std::string makeCacheKey(const RequestConfig &cfg, std::string_view sourceText);

/// Resolve Bearer API key from explicit config first, then environment
/// variable.
std::string resolveApiKey(std::string_view apiKey,
                          std::string_view apiKeyEnvVar);

/// Return true if UTF-8 input contains at least one CJK ideograph.
bool containsChinese(std::string_view text);

/// Return true if UTF-8 input contains at least one translatable letter,
/// ideograph, or syllabic character (excluding pure whitespace, digits, or
/// punctuation).
bool hasTranslatableText(std::string_view text);

/// Resolve the effective target language for sourceText. When autoDirection is
/// enabled and sourceText matches primaryTarget's script, routes to
/// secondTarget; otherwise routes to primaryTarget.
TargetLanguageInfo resolveEffectiveTarget(std::string_view sourceText,
                                          std::string_view primaryTarget,
                                          std::string_view secondTarget,
                                          bool autoDirection);

/// Return true if an Fcitx5 input method entry represents a Chinese IM.
bool isChineseInputMethod(std::string_view languageCode,
                          std::string_view uniqueName);

/// Return true if a committed string should be captured into the phrase buffer.
bool shouldBufferCommit(std::string_view currentBuffer,
                        std::string_view committed);

/// Remove the last UTF-8 codepoint from a string in place.
void popLastUtf8Char(std::string &text);

/// Build the Hy-MT2 translation user prompt for the given target language and
/// optional custom template ({target_lang} and {text} placeholders).
std::string buildTranslationPrompt(std::string_view sourceText,
                                   std::string_view targetLanguage = "English",
                                   std::string_view promptTemplate = {});

/// Build the OpenAI-compatible JSON payload for llama-server.
std::string buildChatRequestJson(const RequestConfig &cfg,
                                 std::string_view sourceText);

/// Parse an OpenAI-compatible chat completion response and trim whitespace.
TranslationResult parseChatResponseJson(std::string_view responseBody);

/// Return a short user-facing label describing a translation failure.
std::string formatErrorLabel(const TranslationResult &result);

/// Format a concise auxDown error message for live preview failures.
std::string formatPreviewError(const TranslationResult &result,
                               bool hasBuffer = false);

/// Format a concise auxDown error message with recovery hints for commit
/// failures.
std::string formatCommitError(const TranslationResult &result,
                              bool hasBuffer = false);

/// Format a concise, key-safe toast message for connection probe results.
std::string formatProbeStatus(const TranslationResult &result,
                              std::string_view providerLabel);

/// Trim leading and trailing ASCII whitespace.
std::string trimWhitespace(std::string_view text);

/// Build the inline shortcut legend for an active phrase buffer.
std::string formatBufferHintLegend(std::string_view targetLanguage = "English");

/// Strip any previously appended "<CODE>: ..." preview and buffer hints from
/// auxDown text.
std::string stripAuxPreview(std::string_view existingAux);

/// Format auxDown text combining any existing Rime text with the preview and
/// optional hints.
std::string formatAuxWithPreview(std::string_view existingAux,
                                 std::string_view preview,
                                 std::string_view targetLanguage = "English",
                                 bool showBufferHints = false);

/// Strip any previously prepended "[SRC] ..." buffer line from auxUp text.
std::string stripAuxBuffer(std::string_view existingAux);

/// Format auxUp text combining the buffered source sentence and existing auxUp.
std::string formatAuxUpWithBuffer(std::string_view existingAux,
                                  std::string_view buffer);

/// Pure, Fcitx5-independent panel and phrase-buffer state machine.
struct PanelState {
    struct RenderedPanel {
        std::string auxUp;
        std::string auxDown;
    };

    std::string sentenceBuffer;
    std::string activePreviewSource;
    std::string pendingCommitSource;
    std::string statusText;

    void beginPreview(std::string source, std::string initialStatus = "...");
    void setPreviewResult(std::string_view source, std::string status);
    void beginCommit(std::string source);
    bool cancelCommit();
    void setCommitFailure(std::string errorStatus);
    void cancelPreview();
    void clearTransient();
    void clearAll();

    bool shouldShowBufferHints() const;
    RenderedPanel renderPanel(std::string_view existingAuxUp,
                              std::string_view existingAuxDown,
                              std::string_view targetLanguage,
                              bool autoTranslateEnabled) const;
};

/// Simple bounded LRU cache for translated sentences.
class TranslationCache {
public:
    explicit TranslationCache(std::size_t maxEntries = 256);

    std::optional<std::string> get(const std::string &key);
    void put(const std::string &key, std::string value);
    bool erase(const std::string &key);
    void clear();

private:
    std::size_t maxEntries_;
    using Entry = std::pair<std::string, std::string>;
    std::list<Entry> lru_;
    std::unordered_map<std::string, std::list<Entry>::iterator> index_;
};

/// Translation work item tracked by TranslationScheduler.
template <typename ContextRef> struct TranslationTask {
    uint64_t generation = 0;
    ContextRef icRef{};
    std::string source;
    RequestConfig reqCfg;
    bool commitOnDone = false;
};

/// Single-worker translation scheduler supporting in-flight preview promotion.
/// Callers must synchronize mutating calls externally (e.g. with a mutex).
template <typename ContextRef> class TranslationScheduler {
public:
    using Task = TranslationTask<ContextRef>;

    /// Enqueue a translation task or promote a matching in-flight task.
    /// Returns true if a new pending task was queued, or false if an active
    /// task was promoted in place or a preview was ignored due to a pending
    /// commit.
    bool enqueue(ContextRef icRef, std::string source, RequestConfig reqCfg,
                 bool commitOnDone) {
        if (commitOnDone && activeTask_.has_value() &&
            !activeCancelled_.load(std::memory_order_acquire) &&
            activeTask_->source == source &&
            sameTranslationParams(activeTask_->reqCfg, reqCfg)) {
            activeTask_->commitOnDone = true;
            activeIsCommit_.store(true, std::memory_order_release);
            activeTask_->icRef = std::move(icRef);
            pendingTask_.reset();
            pendingIsCommit_.store(false, std::memory_order_release);
            return false;
        }

        // Never let a delayed preview overwrite a queued commit.
        if (!commitOnDone && pendingTask_.has_value() &&
            pendingTask_->commitOnDone) {
            return false;
        }

        const uint64_t gen =
            latestGeneration_.fetch_add(1, std::memory_order_acq_rel) + 1;

        Task task;
        task.generation = gen;
        task.icRef = std::move(icRef);
        task.source = std::move(source);
        task.reqCfg = std::move(reqCfg);
        task.commitOnDone = commitOnDone;
        pendingTask_ = std::move(task);
        pendingIsCommit_.store(commitOnDone, std::memory_order_release);
        return true;
    }

    bool hasPending() const { return pendingTask_.has_value(); }

    bool hasPendingCommit() const {
        return pendingIsCommit_.load(std::memory_order_acquire);
    }

    void clearPending() {
        pendingTask_.reset();
        pendingIsCommit_.store(false, std::memory_order_release);
    }

    void cancelActive() {
        if (activeTask_.has_value()) {
            activeCancelled_.store(true, std::memory_order_release);
            activeIsCommit_.store(false, std::memory_order_release);
        }
    }

    bool isActiveCancelled() const {
        return activeCancelled_.load(std::memory_order_acquire);
    }

    uint64_t latestGeneration() const {
        return latestGeneration_.load(std::memory_order_acquire);
    }

    bool activeIsCommit() const {
        return activeIsCommit_.load(std::memory_order_acquire);
    }

    /// Pop the next pending task and record it as active.
    std::optional<Task> beginNext() {
        if (!pendingTask_.has_value()) {
            return std::nullopt;
        }
        Task task = std::move(*pendingTask_);
        pendingTask_.reset();
        pendingIsCommit_.store(false, std::memory_order_release);
        activeCancelled_.store(false, std::memory_order_release);
        activeTask_ = task;
        activeIsCommit_.store(task.commitOnDone, std::memory_order_release);
        return task;
    }

    /// Clear the active task and return its final (possibly promoted) state
    /// when the result should be delivered to the UI/cache handler.
    std::optional<Task> finishActive(bool resultOk) {
        const bool wasCancelled =
            activeCancelled_.exchange(false, std::memory_order_acq_rel);
        activeIsCommit_.store(false, std::memory_order_release);
        if (!activeTask_.has_value()) {
            return std::nullopt;
        }
        Task completed = std::move(*activeTask_);
        activeTask_.reset();
        if (wasCancelled) {
            return std::nullopt;
        }
        if (!completed.commitOnDone && !resultOk &&
            completed.generation != latestGeneration()) {
            return std::nullopt;
        }
        return completed;
    }

private:
    std::atomic<uint64_t> latestGeneration_{0};
    std::atomic<bool> activeIsCommit_{false};
    std::atomic<bool> activeCancelled_{false};
    std::atomic<bool> pendingIsCommit_{false};
    std::optional<Task> pendingTask_;
    std::optional<Task> activeTask_;
};

/// Persistent single-thread HTTP client backed by libcurl.
class HttpTranslator {
public:
    HttpTranslator();
    ~HttpTranslator();

    HttpTranslator(const HttpTranslator &) = delete;
    HttpTranslator &operator=(const HttpTranslator &) = delete;

    using PartialCallback = std::function<void(std::string_view)>;

    TranslationResult translate(const RequestConfig &cfg,
                                std::string_view sourceText,
                                std::function<bool()> shouldCancel = {},
                                PartialCallback onPartial = {});

    /// Send a lightweight non-streaming test completion request to verify
    /// connectivity and credentials.
    TranslationResult probeConnection(const RequestConfig &cfg,
                                      std::function<bool()> shouldCancel = {});

private:
    void *curl_ = nullptr;
};

} // namespace hymt
