#include "translator.h"

#include <nlohmann/json.hpp>

#include <cassert>
#include <string>

int main() {
    using namespace hymt;

    assert(containsChinese("今天天气真好"));
    assert(containsChinese("hello世界"));
    assert(!containsChinese("hello world 123!"));
    assert(!containsChinese(""));

    assert(shouldBufferCommit("", "a"));
    assert(shouldBufferCommit("", "Rust"));
    assert(shouldBufferCommit("", "你好"));
    assert(!shouldBufferCommit("", ""));
    assert(!shouldBufferCommit("", "   \t\n"));
    assert(shouldBufferCommit("a", " "));
    assert(shouldBufferCommit("你好", "world"));

    std::string buf = "今天a好";
    popLastUtf8Char(buf);
    assert(buf == "今天a");
    popLastUtf8Char(buf);
    assert(buf == "今天");
    popLastUtf8Char(buf);
    assert(buf == "今");
    popLastUtf8Char(buf);
    assert(buf.empty());
    popLastUtf8Char(buf);
    assert(buf.empty());

    assert(buildEnglishPrompt("你好") ==
           "Translate the following text into English. Note that you should "
           "only output the translated result without any additional "
           "explanation: 你好");

    RequestConfig cfg;
    const auto reqJson = nlohmann::json::parse(buildChatRequestJson(cfg, "你好"));
    assert(reqJson["model"] == "hy-mt2-1.8b");
    assert(reqJson["stream"] == false);
    assert(reqJson["top_k"] == 20);
    assert(reqJson["messages"].size() == 1);
    assert(reqJson["messages"][0]["role"] == "user");

    const auto okRes = parseChatResponseJson(
        R"({"choices":[{"message":{"content":"  Hello there!\n"}}]})");
    assert(okRes.ok);
    assert(okRes.text == "Hello there!");

    const auto badRes = parseChatResponseJson(R"({"choices":[]})");
    assert(!badRes.ok);

    assert(formatAuxWithPreview("", "Hello") == "EN: Hello");
    assert(formatAuxWithPreview("EN: Old", "New") == "EN: New");
    assert(formatAuxWithPreview("Page 1", "Hello") == "Page 1\nEN: Hello");
    assert(formatAuxWithPreview("Page 1\nEN: Old", "") == "Page 1");

    assert(formatAuxUpWithBuffer("", "今天天气") == "[ZH] 今天天气");
    assert(formatAuxUpWithBuffer("[ZH] 今天", "今天天气") ==
           "[ZH] 今天天气");
    assert(formatAuxUpWithBuffer("jin tian", "今天") == "[ZH] 今天\njin tian");
    assert(formatAuxUpWithBuffer("[ZH] 今天\njin tian", "") == "jin tian");

    TranslationCache cache(2);
    cache.put("a", "A");
    cache.put("b", "B");
    assert(cache.get("a") == "A");
    cache.put("c", "C");
    assert(!cache.get("b").has_value());
    assert(cache.get("a") == "A");
    assert(cache.get("c") == "C");

    // Commit during matching in-flight preview promotes in place (1 request).
    {
        TranslationScheduler<int> sched;
        int translateCalls = 0;

        assert(sched.enqueue(1, "你好", cfg, false));
        const uint64_t previewGen = sched.latestGeneration();
        auto active = sched.beginNext();
        assert(active.has_value());
        assert(!active->commitOnDone);
        ++translateCalls;

        // Commit for the same source + endpoint + model promotes active task.
        assert(!sched.enqueue(2, "你好", cfg, true));
        assert(!sched.hasPending());
        assert(sched.latestGeneration() == previewGen);

        // Repeated commit while still in flight still avoids queueing a 2nd call.
        assert(!sched.enqueue(3, "你好", cfg, true));
        assert(!sched.hasPending());

        auto done = sched.finishActive(true);
        assert(done.has_value());
        assert(done->commitOnDone);
        assert(done->icRef == 3);
        assert(done->source == "你好");
        assert(done->generation == previewGen);
        assert(!sched.hasPending());
        assert(translateCalls == 1);
    }

    // Promoted preview that fails still delivers with commitOnDone = true.
    {
        TranslationScheduler<int> sched;
        assert(sched.enqueue(1, "你好", cfg, false));
        assert(sched.beginNext().has_value());
        assert(!sched.enqueue(2, "你好", cfg, true));

        auto done = sched.finishActive(false);
        assert(done.has_value());
        assert(done->commitOnDone);
        assert(done->icRef == 2);
    }

    // Different source or changed endpoint/model does not promote and queues a 2nd task.
    {
        TranslationScheduler<int> sched;
        assert(sched.enqueue(1, "你好", cfg, false));
        auto first = sched.beginNext();
        assert(first.has_value());

        // Different source queues a new commit task.
        assert(sched.enqueue(1, "世界", cfg, true));
        assert(sched.hasPending());

        // Successful superseded preview is still delivered so it can be cached.
        auto firstDone = sched.finishActive(true);
        assert(firstDone.has_value());
        assert(!firstDone->commitOnDone);
        assert(firstDone->source == "你好");
        assert(firstDone->generation != sched.latestGeneration());

        auto second = sched.beginNext();
        assert(second.has_value());
        assert(second->commitOnDone);
        assert(second->source == "世界");
        auto secondDone = sched.finishActive(true);
        assert(secondDone.has_value());
        assert(secondDone->commitOnDone);
    }

    // Endpoint or model change prevents promotion and drops failed superseded preview.
    {
        TranslationScheduler<int> sched;
        assert(sched.enqueue(1, "你好", cfg, false));
        assert(sched.beginNext().has_value());

        RequestConfig otherModelCfg = cfg;
        otherModelCfg.model = "other-model";
        assert(sched.enqueue(1, "你好", otherModelCfg, true));
        assert(sched.hasPending());

        // Failed superseded preview is skipped.
        assert(!sched.finishActive(false).has_value());

        auto second = sched.beginNext();
        assert(second.has_value());
        assert(second->commitOnDone);
        assert(second->reqCfg.model == "other-model");
        assert(sched.finishActive(true).has_value());

        // Endpoint change also prevents promotion.
        assert(sched.enqueue(1, "你好", cfg, false));
        assert(sched.beginNext().has_value());
        RequestConfig otherEndpointCfg = cfg;
        otherEndpointCfg.endpoint = "http://127.0.0.1:9999/v1/chat/completions";
        assert(sched.enqueue(1, "你好", otherEndpointCfg, true));
        assert(sched.hasPending());
        assert(sched.finishActive(true).has_value());
        auto third = sched.beginNext();
        assert(third.has_value());
        assert(third->reqCfg.endpoint == otherEndpointCfg.endpoint);
    }

    return 0;
}
