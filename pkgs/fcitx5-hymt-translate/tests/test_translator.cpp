#include "translator.h"

#include <nlohmann/json.hpp>

#include <arpa/inet.h>
#include <netinet/in.h>
#include <poll.h>
#include <sys/socket.h>
#include <unistd.h>

#include <atomic>
#include <cassert>
#include <chrono>
#include <string>
#include <thread>

namespace {

void testHttpCancellation() {
    using namespace hymt;

    HttpTranslator http;

    // Pre-cancelled request should return immediately without waiting.
    {
        RequestConfig cfg;
        cfg.endpoint = "http://127.0.0.1:1/v1/chat/completions";
        cfg.timeoutMs = 5000;

        const auto start = std::chrono::steady_clock::now();
        const auto res = http.translate(cfg, "你好", []() { return true; });
        const auto elapsedMs =
            std::chrono::duration_cast<std::chrono::milliseconds>(
                std::chrono::steady_clock::now() - start)
                .count();

        assert(!res.ok);
        assert(res.cancelled);
        assert(elapsedMs < 500);
    }

    // In-flight request against a stalled loopback TCP listener should abort
    // well before timeoutMs once the cancellation predicate flips to true.
    {
        const int listenFd = ::socket(AF_INET, SOCK_STREAM, 0);
        assert(listenFd >= 0);

        int opt = 1;
        ::setsockopt(listenFd, SOL_SOCKET, SO_REUSEADDR, &opt, sizeof(opt));

        sockaddr_in addr{};
        addr.sin_family = AF_INET;
        addr.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
        addr.sin_port = 0;
        assert(::bind(listenFd, reinterpret_cast<sockaddr *>(&addr),
                      sizeof(addr)) == 0);
        assert(::listen(listenFd, 1) == 0);

        socklen_t addrLen = sizeof(addr);
        assert(::getsockname(listenFd, reinterpret_cast<sockaddr *>(&addr),
                             &addrLen) == 0);
        const uint16_t port = ntohs(addr.sin_port);

        std::atomic<bool> accepted{false};
        std::atomic<bool> stopServer{false};
        std::thread serverThread([&]() {
            pollfd pfd{};
            pfd.fd = listenFd;
            pfd.events = POLLIN;
            int clientFd = -1;
            while (!stopServer.load(std::memory_order_acquire)) {
                if (::poll(&pfd, 1, 50) > 0 && (pfd.revents & POLLIN)) {
                    clientFd = ::accept(listenFd, nullptr, nullptr);
                    if (clientFd >= 0) {
                        accepted.store(true, std::memory_order_release);
                        break;
                    }
                }
            }
            if (clientFd >= 0) {
                char buf[256];
                pollfd cpfd{};
                cpfd.fd = clientFd;
                cpfd.events = POLLIN;
                while (!stopServer.load(std::memory_order_acquire)) {
                    if (::poll(&cpfd, 1, 50) > 0) {
                        if (::recv(clientFd, buf, sizeof(buf), 0) <= 0) {
                            break;
                        }
                    }
                }
                ::close(clientFd);
            }
            ::close(listenFd);
        });

        std::atomic<bool> cancelFlag{false};
        std::thread cancelThread([&]() {
            while (!accepted.load(std::memory_order_acquire) &&
                   !stopServer.load(std::memory_order_acquire)) {
                std::this_thread::sleep_for(std::chrono::milliseconds(10));
            }
            std::this_thread::sleep_for(std::chrono::milliseconds(100));
            cancelFlag.store(true, std::memory_order_release);
        });

        RequestConfig cfg;
        cfg.endpoint =
            "http://127.0.0.1:" + std::to_string(port) + "/v1/chat/completions";
        cfg.connectTimeoutMs = 1000;
        cfg.timeoutMs = 5000;

        const auto start = std::chrono::steady_clock::now();
        const auto res = http.translate(cfg, "你好", [&]() {
            return cancelFlag.load(std::memory_order_acquire);
        });
        const auto elapsedMs =
            std::chrono::duration_cast<std::chrono::milliseconds>(
                std::chrono::steady_clock::now() - start)
                .count();

        stopServer.store(true, std::memory_order_release);
        cancelThread.join();
        serverThread.join();

        assert(!res.ok);
        assert(res.cancelled);
        assert(elapsedMs < 3000);
    }

    // Subsequent two-argument call on the same HttpTranslator instance should
    // succeed cleanly after curl_easy_reset clears the previous progress callback.
    {
        const int listenFd = ::socket(AF_INET, SOCK_STREAM, 0);
        assert(listenFd >= 0);

        int opt = 1;
        ::setsockopt(listenFd, SOL_SOCKET, SO_REUSEADDR, &opt, sizeof(opt));

        sockaddr_in addr{};
        addr.sin_family = AF_INET;
        addr.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
        addr.sin_port = 0;
        assert(::bind(listenFd, reinterpret_cast<sockaddr *>(&addr),
                      sizeof(addr)) == 0);
        assert(::listen(listenFd, 1) == 0);

        socklen_t addrLen = sizeof(addr);
        assert(::getsockname(listenFd, reinterpret_cast<sockaddr *>(&addr),
                             &addrLen) == 0);
        const uint16_t port = ntohs(addr.sin_port);

        std::thread serverThread([listenFd]() {
            const int clientFd = ::accept(listenFd, nullptr, nullptr);
            if (clientFd >= 0) {
                char buf[1024];
                (void)::recv(clientFd, buf, sizeof(buf), 0);
                const std::string body =
                    R"({"choices":[{"message":{"content":"Hello"}}]})";
                const std::string resp =
                    "HTTP/1.1 200 OK\r\n"
                    "Content-Type: application/json\r\n"
                    "Content-Length: " +
                    std::to_string(body.size()) +
                    "\r\nConnection: close\r\n\r\n" + body;
                (void)::send(clientFd, resp.data(), resp.size(), 0);
                ::shutdown(clientFd, SHUT_WR);
                ::close(clientFd);
            }
            ::close(listenFd);
        });

        RequestConfig cfg;
        cfg.endpoint =
            "http://127.0.0.1:" + std::to_string(port) + "/v1/chat/completions";
        cfg.connectTimeoutMs = 1000;
        cfg.timeoutMs = 5000;

        const auto res = http.translate(cfg, "你好");
        serverThread.join();

        assert(res.ok);
        assert(!res.cancelled);
        assert(res.text == "Hello");
    }
}

} // namespace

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

    testHttpCancellation();

    // Commit during matching in-flight preview promotes in place (1 request).
    {
        TranslationScheduler<int> sched;
        int translateCalls = 0;

        assert(sched.enqueue(1, "你好", cfg, false));
        const uint64_t previewGen = sched.latestGeneration();
        auto active = sched.beginNext();
        assert(active.has_value());
        assert(!active->commitOnDone);
        assert(!sched.activeIsCommit());
        ++translateCalls;

        // Commit for the same source + endpoint + model promotes active task.
        assert(!sched.enqueue(2, "你好", cfg, true));
        assert(!sched.hasPending());
        assert(sched.activeIsCommit());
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
        assert(!sched.activeIsCommit());
        assert(!sched.hasPending());
        assert(translateCalls == 1);
    }

    // Promoted preview that fails still delivers with commitOnDone = true.
    {
        TranslationScheduler<int> sched;
        assert(sched.enqueue(1, "你好", cfg, false));
        assert(sched.beginNext().has_value());
        assert(!sched.enqueue(2, "你好", cfg, true));
        assert(sched.activeIsCommit());

        auto done = sched.finishActive(false);
        assert(done.has_value());
        assert(done->commitOnDone);
        assert(done->icRef == 2);
        assert(!sched.activeIsCommit());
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
        assert(!sched.activeIsCommit());

        // A delayed preview must not overwrite the pending commit.
        const uint64_t commitGen = sched.latestGeneration();
        assert(!sched.enqueue(1, "其他", cfg, false));
        assert(sched.latestGeneration() == commitGen);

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
        assert(sched.activeIsCommit());
        auto secondDone = sched.finishActive(true);
        assert(secondDone.has_value());
        assert(secondDone->commitOnDone);
        assert(!sched.activeIsCommit());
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
