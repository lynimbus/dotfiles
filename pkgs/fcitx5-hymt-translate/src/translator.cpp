#include "translator.h"

#include <curl/curl.h>
#include <nlohmann/json.hpp>

#include <algorithm>
#include <array>
#include <cctype>
#include <cmath>
#include <cstdlib>
#include <mutex>
#include <utility>

namespace hymt {
namespace {

constexpr std::string_view kBufferPrefix = "[SRC] ";
constexpr std::string_view kHintLegendSuffix =
    " | Shift+Enter: Raw | Esc: Clear";

std::string_view effectivePromptTemplate(std::string_view promptTemplate) {
    if (trimWhitespace(promptTemplate).empty()) {
        return kDefaultPromptTemplate;
    }
    return promptTemplate;
}

long long quantizeDouble(double v) { return std::llround(v * 10000.0); }

constexpr std::array<TargetLanguageInfo, 9> kTargetLanguages = {{
    {"English", "EN", "English", true},
    {"Japanese", "JA", "Japanese", false},
    {"Korean", "KO", "Korean", true},
    {"French", "FR", "French", true},
    {"German", "DE", "German", true},
    {"Spanish", "ES", "Spanish", true},
    {"Russian", "RU", "Russian", true},
    {"SimplifiedChinese", "ZH", "Simplified Chinese", false},
    {"TraditionalChinese", "ZH-TW", "Traditional Chinese", false},
}};

bool equalsIgnoreCase(std::string_view a, std::string_view b) {
    if (a.size() != b.size()) {
        return false;
    }
    for (size_t i = 0; i < a.size(); ++i) {
        if (std::tolower(static_cast<unsigned char>(a[i])) !=
            std::tolower(static_cast<unsigned char>(b[i]))) {
            return false;
        }
    }
    return true;
}

bool startsWithIgnoreCase(std::string_view s, std::string_view prefix) {
    if (s.size() < prefix.size()) {
        return false;
    }
    return equalsIgnoreCase(s.substr(0, prefix.size()), prefix);
}

bool isPluginAuxDownLine(std::string_view line) {
    for (const auto &lang : kTargetLanguages) {
        if (line.size() >= lang.code.size() + 2 &&
            line.starts_with(lang.code) &&
            line.substr(lang.code.size(), 2) == ": ") {
            return true;
        }
    }
    if (line.starts_with("Enter: ") &&
        line.find(kHintLegendSuffix) != std::string_view::npos) {
        return true;
    }
    return false;
}

struct WriteContext {
    CURL *handle = nullptr;
    bool stream = false;
    const std::function<bool()> *shouldCancel = nullptr;
    const HttpTranslator::PartialCallback *onPartial = nullptr;
    std::string rawBody;
    std::string lineBuffer;
    std::string accumulatedText;
    bool sawSseData = false;
    bool streamDone = false;
    bool cancelled = false;
};

void processSseLine(std::string_view line, WriteContext &ctx) {
    if (ctx.streamDone) {
        return;
    }
    if (!line.empty() && line.back() == '\r') {
        line.remove_suffix(1);
    }
    if (line.empty() || line.starts_with(":")) {
        return;
    }
    if (!line.starts_with("data:")) {
        return;
    }

    ctx.sawSseData = true;
    const std::string payload = trimWhitespace(line.substr(5));
    if (payload.empty()) {
        return;
    }
    if (payload == "[DONE]") {
        ctx.streamDone = true;
        return;
    }

    const auto parsed = nlohmann::json::parse(payload, nullptr, false);
    if (parsed.is_discarded() || !parsed.is_object() ||
        !parsed.contains("choices") || !parsed["choices"].is_array() ||
        parsed["choices"].empty()) {
        return;
    }

    const auto &first = parsed["choices"][0];
    if (!first.is_object() || !first.contains("delta") ||
        !first["delta"].is_object() || !first["delta"].contains("content") ||
        !first["delta"]["content"].is_string()) {
        return;
    }

    const std::string delta = first["delta"]["content"].get<std::string>();
    if (delta.empty()) {
        return;
    }
    ctx.accumulatedText.append(delta);
    if (ctx.onPartial && *(ctx.onPartial)) {
        try {
            (*(ctx.onPartial))(ctx.accumulatedText);
        } catch (...) {
        }
    }
}

size_t writeCurlCallback(char *ptr, size_t size, size_t nmemb,
                         void *userdata) noexcept {
    const size_t total = size * nmemb;
    auto *ctx = static_cast<WriteContext *>(userdata);
    if (!ctx) {
        return 0;
    }
    if (ctx->shouldCancel && *(ctx->shouldCancel)) {
        try {
            if ((*(ctx->shouldCancel))()) {
                ctx->cancelled = true;
                return 0;
            }
        } catch (...) {
            ctx->cancelled = true;
            return 0;
        }
    }
    if (total == 0) {
        return 0;
    }

    try {
        long status = 0;
        if (ctx->handle) {
            curl_easy_getinfo(ctx->handle, CURLINFO_RESPONSE_CODE, &status);
        }
        const bool parseSse =
            ctx->stream && (status == 0 || (status >= 200 && status < 300));
        if (!parseSse) {
            ctx->rawBody.append(ptr, total);
            return total;
        }

        if (!ctx->sawSseData) {
            ctx->rawBody.append(ptr, total);
        }
        if (ctx->streamDone) {
            return total;
        }

        ctx->lineBuffer.append(ptr, total);
        size_t lineStart = 0;
        while (true) {
            const size_t nl = ctx->lineBuffer.find('\n', lineStart);
            if (nl == std::string::npos) {
                break;
            }
            if (ctx->shouldCancel && *(ctx->shouldCancel) &&
                (*(ctx->shouldCancel))()) {
                ctx->cancelled = true;
                return 0;
            }
            processSseLine(std::string_view(ctx->lineBuffer.data() + lineStart,
                                            nl - lineStart),
                           *ctx);
            lineStart = nl + 1;
            if (ctx->streamDone) {
                lineStart = ctx->lineBuffer.size();
                break;
            }
        }
        if (lineStart > 0) {
            ctx->lineBuffer.erase(0, lineStart);
        }
    } catch (...) {
        return 0;
    }
    return total;
}

int xferInfoCurlCallback(void *clientp, curl_off_t /*dltotal*/,
                         curl_off_t /*dlnow*/, curl_off_t /*ultotal*/,
                         curl_off_t /*ulnow*/) noexcept {
    auto *shouldCancel = static_cast<std::function<bool()> *>(clientp);
    if (!shouldCancel || !*shouldCancel) {
        return 0;
    }
    try {
        return (*shouldCancel)() ? 1 : 0;
    } catch (...) {
        return 1;
    }
}

void ensureCurlGlobalInit() {
    static std::once_flag flag;
    std::call_once(flag, []() { curl_global_init(CURL_GLOBAL_DEFAULT); });
}

bool isCjkIdeograph(uint32_t cp) {
    return (cp >= 0x4E00 && cp <= 0x9FFF) || // CJK Unified Ideographs
           (cp >= 0x3400 && cp <= 0x4DBF) || // Extension A
           (cp >= 0xF900 && cp <= 0xFAFF) || // Compatibility Ideographs
           (cp >= 0x20000 && cp <= 0x2EBEF); // Extensions B-F
}

bool isKana(uint32_t cp) {
    return (cp >= 0x3040 && cp <= 0x309F) || // Hiragana
           (cp >= 0x30A0 && cp <= 0x30FF) || // Katakana
           (cp >= 0x31F0 && cp <= 0x31FF) || // Katakana Phonetic Extensions
           (cp >= 0xFF66 && cp <= 0xFF9D);   // Halfwidth Katakana
}

bool isHangul(uint32_t cp) {
    return (cp >= 0xAC00 && cp <= 0xD7AF) || // Hangul Syllables
           (cp >= 0x1100 && cp <= 0x11FF) || // Hangul Jamo
           (cp >= 0x3130 && cp <= 0x318F);   // Hangul Compatibility Jamo
}

bool isCyrillic(uint32_t cp) {
    return (cp >= 0x0400 && cp <= 0x04FF) || // Cyrillic
           (cp >= 0x0500 && cp <= 0x052F);   // Cyrillic Supplement
}

bool isLatinLetter(uint32_t cp) {
    return (cp >= 'A' && cp <= 'Z') || (cp >= 'a' && cp <= 'z') ||
           (cp >= 0x00C0 && cp <= 0x00FF && cp != 0x00D7 && cp != 0x00F7) ||
           (cp >= 0x0100 && cp <= 0x024F);
}

bool isOtherLetter(uint32_t cp) {
    return (cp >= 0x0370 && cp <= 0x03FF) || // Greek and Coptic
           (cp >= 0x0590 && cp <= 0x05FF) || // Hebrew
           (cp >= 0x0600 && cp <= 0x06FF) || // Arabic
           (cp >= 0x0900 && cp <= 0x097F) || // Devanagari
           (cp >= 0x0E00 && cp <= 0x0E7F);   // Thai
}

struct ScriptProfile {
    bool hasCjk = false;
    bool hasKana = false;
    bool hasHangul = false;
    bool hasCyrillic = false;
    bool hasLatin = false;
    bool hasOtherLetter = false;

    bool hasAnyLetter() const {
        return hasCjk || hasKana || hasHangul || hasCyrillic || hasLatin ||
               hasOtherLetter;
    }
};

bool decodeNextUtf8(std::string_view s, size_t &i, uint32_t &cp) {
    if (i >= s.size()) {
        return false;
    }
    const auto b0 = static_cast<uint8_t>(s[i]);
    if (b0 < 0x80) {
        cp = b0;
        ++i;
        return true;
    }
    size_t len = 0;
    uint32_t val = 0;
    if ((b0 & 0xE0) == 0xC0) {
        len = 2;
        val = b0 & 0x1F;
    } else if ((b0 & 0xF0) == 0xE0) {
        len = 3;
        val = b0 & 0x0F;
    } else if ((b0 & 0xF8) == 0xF0) {
        len = 4;
        val = b0 & 0x07;
    } else {
        cp = 0xFFFD;
        ++i;
        return true;
    }

    if (i + len > s.size()) {
        cp = 0xFFFD;
        i = s.size();
        return true;
    }
    for (size_t k = 1; k < len; ++k) {
        const auto bk = static_cast<uint8_t>(s[i + k]);
        if ((bk & 0xC0) != 0x80) {
            cp = 0xFFFD;
            ++i;
            return true;
        }
        val = (val << 6) | (bk & 0x3F);
    }
    cp = val;
    i += len;
    return true;
}

ScriptProfile analyzeScripts(std::string_view text) {
    ScriptProfile profile;
    size_t i = 0;
    uint32_t cp = 0;
    while (decodeNextUtf8(text, i, cp)) {
        if (isCjkIdeograph(cp)) {
            profile.hasCjk = true;
        } else if (isKana(cp)) {
            profile.hasKana = true;
        } else if (isHangul(cp)) {
            profile.hasHangul = true;
        } else if (isCyrillic(cp)) {
            profile.hasCyrillic = true;
        } else if (isLatinLetter(cp)) {
            profile.hasLatin = true;
        } else if (isOtherLetter(cp)) {
            profile.hasOtherLetter = true;
        }
    }
    return profile;
}

bool sourceMatchesTargetScript(const ScriptProfile &profile,
                               std::string_view targetId) {
    if (targetId == "SimplifiedChinese" || targetId == "TraditionalChinese") {
        return profile.hasCjk && !profile.hasKana && !profile.hasHangul;
    }
    if (targetId == "Japanese") {
        return profile.hasKana;
    }
    if (targetId == "Korean") {
        return profile.hasHangul;
    }
    if (targetId == "Russian") {
        return profile.hasCyrillic && !profile.hasCjk && !profile.hasKana &&
               !profile.hasHangul;
    }
    // Latin-script targets (English, French, German, Spanish): only treat as
    // matching when the text has Latin letters and no CJK/Kana/Hangul/Cyrillic.
    return profile.hasLatin && !profile.hasCjk && !profile.hasKana &&
           !profile.hasHangul && !profile.hasCyrillic;
}

} // namespace

TargetLanguageInfo resolveTargetLanguage(std::string_view lang) {
    for (const auto &entry : kTargetLanguages) {
        if (equalsIgnoreCase(lang, entry.id) ||
            equalsIgnoreCase(lang, entry.code) ||
            equalsIgnoreCase(lang, entry.promptName)) {
            return entry;
        }
    }
    return kTargetLanguages[0];
}

std::string_view nextTargetLanguageId(std::string_view current) {
    for (size_t i = 0; i < kTargetLanguages.size(); ++i) {
        if (equalsIgnoreCase(current, kTargetLanguages[i].id) ||
            equalsIgnoreCase(current, kTargetLanguages[i].code)) {
            return kTargetLanguages[(i + 1) % kTargetLanguages.size()].id;
        }
    }
    return kTargetLanguages[1].id;
}

bool sameTranslationParams(const RequestConfig &a, const RequestConfig &b) {
    if (a.endpoint != b.endpoint || a.model != b.model ||
        resolveTargetLanguage(a.targetLanguage).code !=
            resolveTargetLanguage(b.targetLanguage).code ||
        a.apiKey != b.apiKey || a.stream != b.stream ||
        trimWhitespace(a.systemPrompt) != trimWhitespace(b.systemPrompt) ||
        effectivePromptTemplate(a.promptTemplate) !=
            effectivePromptTemplate(b.promptTemplate) ||
        a.maxTokens != b.maxTokens ||
        quantizeDouble(a.temperature) != quantizeDouble(b.temperature) ||
        quantizeDouble(a.topP) != quantizeDouble(b.topP) ||
        a.enableLlamaCppSampling != b.enableLlamaCppSampling) {
        return false;
    }
    if (a.enableLlamaCppSampling) {
        return a.topK == b.topK && quantizeDouble(a.repetitionPenalty) ==
                                       quantizeDouble(b.repetitionPenalty);
    }
    return true;
}

std::string makeCacheKey(std::string_view targetLanguage,
                         std::string_view sourceText, std::string_view endpoint,
                         std::string_view model) {
    const auto info = resolveTargetLanguage(targetLanguage);
    std::string key;
    key.reserve(endpoint.size() + 1 + model.size() + 1 + info.code.size() + 1 +
                sourceText.size());
    key.append(endpoint);
    key.push_back('\x1f');
    key.append(model);
    key.push_back('\x1f');
    key.append(info.code);
    key.push_back('\x1f');
    key.append(sourceText);
    return key;
}

std::string makeCacheKey(const RequestConfig &cfg,
                         std::string_view sourceText) {
    const auto info = resolveTargetLanguage(cfg.targetLanguage);
    const std::string sysPrompt = trimWhitespace(cfg.systemPrompt);
    const std::string_view tmpl = effectivePromptTemplate(cfg.promptTemplate);

    std::string key;
    key.reserve(cfg.endpoint.size() + cfg.model.size() + info.code.size() +
                sysPrompt.size() + tmpl.size() + sourceText.size() + 64);
    key.append(cfg.endpoint);
    key.push_back('\x1f');
    key.append(cfg.model);
    key.push_back('\x1f');
    key.append(info.code);
    key.push_back('\x1f');
    key.append(sysPrompt);
    key.push_back('\x1f');
    key.append(tmpl);
    key.push_back('\x1f');
    key.append(std::to_string(cfg.maxTokens));
    key.push_back('\x1f');
    key.append(std::to_string(quantizeDouble(cfg.temperature)));
    key.push_back('\x1f');
    key.append(std::to_string(quantizeDouble(cfg.topP)));
    key.push_back('\x1f');
    key.push_back(cfg.enableLlamaCppSampling ? '1' : '0');
    if (cfg.enableLlamaCppSampling) {
        key.push_back('\x1f');
        key.append(std::to_string(cfg.topK));
        key.push_back('\x1f');
        key.append(std::to_string(quantizeDouble(cfg.repetitionPenalty)));
    }
    key.push_back('\x1f');
    key.append(sourceText);
    return key;
}

std::string resolveApiKey(std::string_view apiKey,
                          std::string_view apiKeyEnvVar) {
    if (std::string trimmed = trimWhitespace(apiKey); !trimmed.empty()) {
        return trimmed;
    }
    const std::string envName = trimWhitespace(apiKeyEnvVar);
    if (envName.empty()) {
        return {};
    }
    if (const char *envVal = std::getenv(envName.c_str())) {
        return trimWhitespace(envVal);
    }
    return {};
}

bool containsChinese(std::string_view text) {
    size_t i = 0;
    uint32_t cp = 0;
    while (decodeNextUtf8(text, i, cp)) {
        if (isCjkIdeograph(cp)) {
            return true;
        }
    }
    return false;
}

bool hasTranslatableText(std::string_view text) {
    return analyzeScripts(text).hasAnyLetter();
}

TargetLanguageInfo resolveEffectiveTarget(std::string_view sourceText,
                                          std::string_view primaryTarget,
                                          std::string_view secondTarget,
                                          bool autoDirection) {
    const auto primary = resolveTargetLanguage(primaryTarget);
    if (!autoDirection) {
        return primary;
    }
    const auto secondary = resolveTargetLanguage(secondTarget);
    if (primary.id == secondary.id) {
        return primary;
    }
    const ScriptProfile profile = analyzeScripts(sourceText);
    if (sourceMatchesTargetScript(profile, primary.id)) {
        return secondary;
    }
    return primary;
}

bool isChineseInputMethod(std::string_view languageCode,
                          std::string_view uniqueName) {
    if (startsWithIgnoreCase(languageCode, "zh")) {
        return true;
    }
    if (equalsIgnoreCase(uniqueName, "rime")) {
        return true;
    }
    return false;
}

bool shouldBufferCommit(std::string_view currentBuffer,
                        std::string_view committed) {
    if (committed.empty()) {
        return false;
    }
    if (currentBuffer.empty() && trimWhitespace(committed).empty()) {
        return false;
    }
    return true;
}

void popLastUtf8Char(std::string &text) {
    if (text.empty()) {
        return;
    }
    size_t pos = text.size() - 1;
    while (pos > 0 && (static_cast<uint8_t>(text[pos]) & 0xC0) == 0x80) {
        --pos;
    }
    text.resize(pos);
}

std::string buildTranslationPrompt(std::string_view sourceText,
                                   std::string_view targetLanguage,
                                   std::string_view promptTemplate) {
    const auto info = resolveTargetLanguage(targetLanguage);
    const std::string_view tmpl = effectivePromptTemplate(promptTemplate);
    constexpr std::string_view kTargetPlaceholder = "{target_lang}";
    constexpr std::string_view kTextPlaceholder = "{text}";

    std::string prompt;
    prompt.reserve(tmpl.size() + info.promptName.size() + sourceText.size());
    bool sawTextPlaceholder = false;
    for (size_t i = 0; i < tmpl.size();) {
        const std::string_view rest = tmpl.substr(i);
        if (rest.starts_with(kTargetPlaceholder)) {
            prompt.append(info.promptName);
            i += kTargetPlaceholder.size();
        } else if (rest.starts_with(kTextPlaceholder)) {
            prompt.append(sourceText);
            sawTextPlaceholder = true;
            i += kTextPlaceholder.size();
        } else {
            prompt.push_back(tmpl[i]);
            ++i;
        }
    }

    if (!sawTextPlaceholder) {
        if (!prompt.empty()) {
            const char last = prompt.back();
            if (last != ' ' && last != '\t' && last != '\r' && last != '\n') {
                prompt.push_back(' ');
            }
        }
        prompt.append(sourceText);
    }
    return prompt;
}

std::string buildChatRequestJson(const RequestConfig &cfg,
                                 std::string_view sourceText) {
    nlohmann::json messages = nlohmann::json::array();
    const std::string sysPrompt = trimWhitespace(cfg.systemPrompt);
    if (!sysPrompt.empty()) {
        messages.push_back({
            {"role", "system"},
            {"content", sysPrompt},
        });
    }
    messages.push_back({
        {"role", "user"},
        {"content", buildTranslationPrompt(sourceText, cfg.targetLanguage,
                                           cfg.promptTemplate)},
    });

    nlohmann::json body = {
        {"model", cfg.model},
        {"messages", std::move(messages)},
        {"temperature", cfg.temperature},
        {"top_p", cfg.topP},
        {"max_tokens", cfg.maxTokens},
        {"stream", cfg.stream},
    };
    if (cfg.enableLlamaCppSampling) {
        body["top_k"] = cfg.topK;
        body["repetition_penalty"] = cfg.repetitionPenalty;
    }
    return body.dump();
}

std::string trimWhitespace(std::string_view text) {
    const auto isWs = [](char ch) {
        return ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n';
    };
    size_t start = 0;
    while (start < text.size() && isWs(text[start])) {
        ++start;
    }
    size_t end = text.size();
    while (end > start && isWs(text[end - 1])) {
        --end;
    }
    return std::string(text.substr(start, end - start));
}

TranslationResult parseChatResponseJson(std::string_view responseBody) {
    TranslationResult res;
    nlohmann::json parsed;
    try {
        parsed = nlohmann::json::parse(responseBody);
    } catch (const std::exception &e) {
        res.errorKind = TranslationErrorKind::InvalidResponse;
        res.error = std::string("JSON parse error: ") + e.what();
        return res;
    }

    if (!parsed.is_object() || !parsed.contains("choices") ||
        !parsed["choices"].is_array() || parsed["choices"].empty()) {
        res.errorKind = TranslationErrorKind::InvalidResponse;
        res.error = "Missing choices in response";
        return res;
    }

    const auto &first = parsed["choices"][0];
    if (!first.is_object() || !first.contains("message") ||
        !first["message"].is_object() ||
        !first["message"].contains("content") ||
        !first["message"]["content"].is_string()) {
        res.errorKind = TranslationErrorKind::InvalidResponse;
        res.error = "Missing message.content in response";
        return res;
    }

    res.text = trimWhitespace(first["message"]["content"].get<std::string>());
    if (res.text.empty()) {
        res.errorKind = TranslationErrorKind::InvalidResponse;
        res.error = "Empty translation text";
        return res;
    }

    res.ok = true;
    res.errorKind = TranslationErrorKind::None;
    return res;
}

std::string formatErrorLabel(const TranslationResult &result) {
    switch (result.errorKind) {
    case TranslationErrorKind::Unreachable:
        return "offline";
    case TranslationErrorKind::Timeout:
        return "timeout";
    case TranslationErrorKind::ServerLoading:
        return "model loading";
    case TranslationErrorKind::HttpError:
        if (result.httpStatus > 0) {
            return "HTTP " + std::to_string(result.httpStatus);
        }
        return "HTTP error";
    case TranslationErrorKind::InvalidResponse:
        return "bad response";
    case TranslationErrorKind::Cancelled:
        return "cancelled";
    case TranslationErrorKind::None:
        break;
    }
    return "failed";
}

std::string formatPreviewError(const TranslationResult &result,
                               bool hasBuffer) {
    const std::string label = formatErrorLabel(result);
    if (hasBuffer) {
        return "(" + label + " - Shift+Enter: raw)";
    }
    return "(" + label + ")";
}

std::string formatCommitError(const TranslationResult &result, bool hasBuffer) {
    const std::string label = formatErrorLabel(result);
    if (hasBuffer) {
        return "(" + label + "; Enter: retry, Shift+Enter: raw, Esc: clear)";
    }
    return "(" + label + ")";
}

std::string formatProbeStatus(const TranslationResult &result,
                              std::string_view providerLabel) {
    std::string prefix = "Hy-MT2 (";
    prefix.append(providerLabel);
    prefix.append("): ");
    if (result.ok) {
        return prefix + "connected";
    }
    if (result.httpStatus == 401 || result.httpStatus == 403) {
        return prefix + "auth failed (HTTP " +
               std::to_string(result.httpStatus) + ")";
    }
    return prefix + formatErrorLabel(result);
}

std::string formatBufferHintLegend(std::string_view targetLanguage) {
    const auto info = resolveTargetLanguage(targetLanguage);
    std::string out = "Enter: ";
    out.append(info.code);
    out.append(kHintLegendSuffix);
    return out;
}

std::string stripAuxPreview(std::string_view existingAux) {
    if (existingAux.empty()) {
        return {};
    }
    std::string out;
    size_t start = 0;
    while (start <= existingAux.size()) {
        const size_t nl = existingAux.find('\n', start);
        const std::string_view line =
            nl == std::string_view::npos
                ? existingAux.substr(start)
                : existingAux.substr(start, nl - start);
        if (!isPluginAuxDownLine(line)) {
            if (!out.empty()) {
                out.push_back('\n');
            }
            out.append(line);
        }
        if (nl == std::string_view::npos) {
            break;
        }
        start = nl + 1;
    }
    return out;
}

std::string formatAuxWithPreview(std::string_view existingAux,
                                 std::string_view preview,
                                 std::string_view targetLanguage,
                                 bool showBufferHints) {
    std::string out = stripAuxPreview(existingAux);
    if (preview.empty() && !showBufferHints) {
        return out;
    }
    const auto info = resolveTargetLanguage(targetLanguage);
    if (!preview.empty()) {
        if (!out.empty()) {
            out.push_back('\n');
        }
        out.append(info.code);
        out.append(": ");
        out.append(preview);
    }
    if (showBufferHints) {
        if (!out.empty()) {
            out.push_back('\n');
        }
        out.append(formatBufferHintLegend(targetLanguage));
    }
    return out;
}

std::string stripAuxBuffer(std::string_view existingAux) {
    if (!existingAux.starts_with(kBufferPrefix)) {
        return std::string(existingAux);
    }
    const size_t nl = existingAux.find('\n');
    if (nl == std::string_view::npos) {
        return {};
    }
    return std::string(existingAux.substr(nl + 1));
}

std::string formatAuxUpWithBuffer(std::string_view existingAux,
                                  std::string_view buffer) {
    std::string rest = stripAuxBuffer(existingAux);
    if (buffer.empty()) {
        return rest;
    }
    std::string out = std::string(kBufferPrefix) + std::string(buffer);
    if (!rest.empty()) {
        out.push_back('\n');
        out.append(rest);
    }
    return out;
}

void PanelState::beginPreview(std::string source, std::string initialStatus) {
    activePreviewSource = std::move(source);
    statusText = std::move(initialStatus);
}

void PanelState::setPreviewResult(std::string_view source, std::string status) {
    if (!pendingCommitSource.empty() || activePreviewSource != source) {
        return;
    }
    statusText = std::move(status);
}

void PanelState::beginCommit(std::string source) {
    activePreviewSource.clear();
    pendingCommitSource = std::move(source);
    statusText = "translating...";
}

bool PanelState::cancelCommit() {
    if (pendingCommitSource.empty()) {
        return false;
    }
    pendingCommitSource.clear();
    statusText.clear();
    return true;
}

void PanelState::setCommitFailure(std::string errorStatus) {
    pendingCommitSource.clear();
    statusText = std::move(errorStatus);
}

void PanelState::cancelPreview() {
    activePreviewSource.clear();
    if (pendingCommitSource.empty()) {
        statusText.clear();
    }
}

void PanelState::clearTransient() {
    activePreviewSource.clear();
    pendingCommitSource.clear();
    statusText.clear();
}

void PanelState::clearAll() {
    sentenceBuffer.clear();
    clearTransient();
}

bool PanelState::shouldShowBufferHints() const {
    if (sentenceBuffer.empty()) {
        return false;
    }
    // Avoid duplicating recovery keys when a commit error already lists them.
    if (statusText.find("Enter: retry") != std::string::npos) {
        return false;
    }
    return true;
}

PanelState::RenderedPanel PanelState::renderPanel(
    std::string_view existingAuxUp, std::string_view existingAuxDown,
    std::string_view targetLanguage, bool autoTranslateEnabled) const {
    RenderedPanel out;
    if (!autoTranslateEnabled) {
        out.auxUp = formatAuxUpWithBuffer(existingAuxUp, "");
        if (!pendingCommitSource.empty()) {
            out.auxDown = formatAuxWithPreview(existingAuxDown, statusText,
                                               targetLanguage, false);
        } else {
            out.auxDown = stripAuxPreview(existingAuxDown);
        }
        return out;
    }
    out.auxUp = formatAuxUpWithBuffer(existingAuxUp, sentenceBuffer);
    out.auxDown = formatAuxWithPreview(existingAuxDown, statusText,
                                       targetLanguage, shouldShowBufferHints());
    return out;
}

TranslationCache::TranslationCache(std::size_t maxEntries)
    : maxEntries_(maxEntries == 0 ? 1 : maxEntries) {}

std::optional<std::string> TranslationCache::get(const std::string &key) {
    auto it = index_.find(key);
    if (it == index_.end()) {
        return std::nullopt;
    }
    lru_.splice(lru_.begin(), lru_, it->second);
    return it->second->second;
}

void TranslationCache::put(const std::string &key, std::string value) {
    auto it = index_.find(key);
    if (it != index_.end()) {
        it->second->second = std::move(value);
        lru_.splice(lru_.begin(), lru_, it->second);
        return;
    }

    if (lru_.size() >= maxEntries_) {
        const auto &oldest = lru_.back();
        index_.erase(oldest.first);
        lru_.pop_back();
    }
    lru_.emplace_front(key, std::move(value));
    index_[key] = lru_.begin();
}

bool TranslationCache::erase(const std::string &key) {
    auto it = index_.find(key);
    if (it == index_.end()) {
        return false;
    }
    lru_.erase(it->second);
    index_.erase(it);
    return true;
}

void TranslationCache::clear() {
    lru_.clear();
    index_.clear();
}

HttpTranslator::HttpTranslator() {
    ensureCurlGlobalInit();
    curl_ = curl_easy_init();
}

HttpTranslator::~HttpTranslator() {
    if (curl_) {
        CURL *handle = static_cast<CURL *>(curl_);
        curl_easy_reset(handle);
        curl_easy_cleanup(handle);
        curl_ = nullptr;
    }
}

TranslationResult HttpTranslator::translate(const RequestConfig &cfg,
                                            std::string_view sourceText,
                                            std::function<bool()> shouldCancel,
                                            PartialCallback onPartial) {
    TranslationResult out;
    if (shouldCancel && shouldCancel()) {
        out.cancelled = true;
        out.errorKind = TranslationErrorKind::Cancelled;
        return out;
    }
    if (!curl_) {
        out.errorKind = TranslationErrorKind::Unreachable;
        out.error = "curl handle not initialized";
        return out;
    }

    CURL *handle = static_cast<CURL *>(curl_);
    curl_easy_reset(handle);

    const std::string payload = buildChatRequestJson(cfg, sourceText);
    WriteContext writeCtx;
    writeCtx.handle = handle;
    writeCtx.stream = cfg.stream;
    writeCtx.shouldCancel = shouldCancel ? &shouldCancel : nullptr;
    writeCtx.onPartial = onPartial ? &onPartial : nullptr;

    struct curl_slist *headers = nullptr;
    headers = curl_slist_append(headers, "Content-Type: application/json");
    if (!cfg.apiKey.empty()) {
        const std::string authHeader = "Authorization: Bearer " + cfg.apiKey;
        headers = curl_slist_append(headers, authHeader.c_str());
    }
    if (cfg.stream) {
        headers = curl_slist_append(headers, "Accept: text/event-stream");
    }

    curl_easy_setopt(handle, CURLOPT_URL, cfg.endpoint.c_str());
    curl_easy_setopt(handle, CURLOPT_HTTPHEADER, headers);
    curl_easy_setopt(handle, CURLOPT_POST, 1L);
    curl_easy_setopt(handle, CURLOPT_POSTFIELDS, payload.c_str());
    curl_easy_setopt(handle, CURLOPT_POSTFIELDSIZE,
                     static_cast<long>(payload.size()));
    curl_easy_setopt(handle, CURLOPT_WRITEFUNCTION, writeCurlCallback);
    curl_easy_setopt(handle, CURLOPT_WRITEDATA, &writeCtx);
    curl_easy_setopt(handle, CURLOPT_CONNECTTIMEOUT_MS, cfg.connectTimeoutMs);
    curl_easy_setopt(handle, CURLOPT_TIMEOUT_MS, cfg.timeoutMs);
    curl_easy_setopt(handle, CURLOPT_NOSIGNAL, 1L);
    if (shouldCancel) {
        curl_easy_setopt(handle, CURLOPT_NOPROGRESS, 0L);
        curl_easy_setopt(handle, CURLOPT_XFERINFOFUNCTION,
                         xferInfoCurlCallback);
        curl_easy_setopt(handle, CURLOPT_XFERINFODATA, &shouldCancel);
    }

    const CURLcode rc = curl_easy_perform(handle);
    long httpStatus = 0;
    if (rc == CURLE_OK) {
        curl_easy_getinfo(handle, CURLINFO_RESPONSE_CODE, &httpStatus);
    }
    // Clear stack-pointing callbacks/buffers before freeing headers or
    // returning (preserves libcurl's keep-alive connection cache).
    curl_easy_reset(handle);
    curl_slist_free_all(headers);

    out.httpStatus = httpStatus;
    if (rc != CURLE_OK) {
        if (rc == CURLE_ABORTED_BY_CALLBACK || writeCtx.cancelled) {
            out.cancelled = true;
            out.errorKind = TranslationErrorKind::Cancelled;
        } else if (rc == CURLE_OPERATION_TIMEDOUT) {
            out.errorKind = TranslationErrorKind::Timeout;
        } else {
            out.errorKind = TranslationErrorKind::Unreachable;
        }
        out.error = curl_easy_strerror(rc);
        return out;
    }
    if (httpStatus < 200 || httpStatus >= 300) {
        out.httpStatus = httpStatus;
        out.errorKind = httpStatus == 503 ? TranslationErrorKind::ServerLoading
                                          : TranslationErrorKind::HttpError;
        out.error = "HTTP status " + std::to_string(httpStatus);
        return out;
    }

    if (cfg.stream) {
        if (!writeCtx.lineBuffer.empty() && !writeCtx.streamDone) {
            processSseLine(writeCtx.lineBuffer, writeCtx);
        }
        if (writeCtx.sawSseData) {
            out.text = trimWhitespace(writeCtx.accumulatedText);
            if (out.text.empty()) {
                out.error = "Empty translation text";
                return out;
            }
            out.ok = true;
            return out;
        }
    }

    auto parsed = parseChatResponseJson(writeCtx.rawBody);
    parsed.httpStatus = httpStatus;
    return parsed;
}

TranslationResult
HttpTranslator::probeConnection(const RequestConfig &cfg,
                                std::function<bool()> shouldCancel) {
    RequestConfig probeCfg = cfg;
    probeCfg.stream = false;
    probeCfg.maxTokens =
        probeCfg.maxTokens > 0 ? std::min(probeCfg.maxTokens, 16) : 16;
    return translate(probeCfg, "你好", std::move(shouldCancel));
}

} // namespace hymt
