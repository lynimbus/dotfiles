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

    return 0;
}
