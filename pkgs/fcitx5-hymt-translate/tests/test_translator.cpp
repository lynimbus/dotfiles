#include "translator.h"

#include <nlohmann/json.hpp>

#include <arpa/inet.h>
#include <netinet/in.h>
#include <poll.h>
#include <sys/socket.h>
#include <unistd.h>

#include <atomic>
#undef NDEBUG
#include <cassert>
#include <chrono>
#include <cstdint>
#include <cstdlib>
#include <string>
#include <thread>
#include <utility>
#include <vector>

namespace {

class ScopedFd {
public:
    explicit ScopedFd(int fd = -1) : fd_(fd) {}
    ~ScopedFd() {
        if (fd_ >= 0) {
            ::close(fd_);
        }
    }

    ScopedFd(const ScopedFd &) = delete;
    ScopedFd &operator=(const ScopedFd &) = delete;

    ScopedFd(ScopedFd &&other) noexcept : fd_(std::exchange(other.fd_, -1)) {}
    ScopedFd &operator=(ScopedFd &&other) noexcept {
        if (this != &other) {
            if (fd_ >= 0) {
                ::close(fd_);
            }
            fd_ = std::exchange(other.fd_, -1);
        }
        return *this;
    }

    int get() const { return fd_; }
    bool valid() const { return fd_ >= 0; }

private:
    int fd_ = -1;
};

class LoopbackListener {
public:
    LoopbackListener() : listenFd_(::socket(AF_INET, SOCK_STREAM, 0)) {
        assert(listenFd_.valid());

        int opt = 1;
        ::setsockopt(listenFd_.get(), SOL_SOCKET, SO_REUSEADDR, &opt,
                     sizeof(opt));

        sockaddr_in addr{};
        addr.sin_family = AF_INET;
        addr.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
        addr.sin_port = 0;
        assert(::bind(listenFd_.get(), reinterpret_cast<sockaddr *>(&addr),
                      sizeof(addr)) == 0);
        assert(::listen(listenFd_.get(), 1) == 0);

        socklen_t addrLen = sizeof(addr);
        assert(::getsockname(listenFd_.get(),
                             reinterpret_cast<sockaddr *>(&addr),
                             &addrLen) == 0);
        port_ = ntohs(addr.sin_port);
    }

    LoopbackListener(const LoopbackListener &) = delete;
    LoopbackListener &operator=(const LoopbackListener &) = delete;

    int fd() const { return listenFd_.get(); }
    uint16_t port() const { return port_; }

    std::string endpointUrl() const {
        return "http://127.0.0.1:" + std::to_string(port()) +
               "/v1/chat/completions";
    }

    ScopedFd accept() const {
        return ScopedFd(::accept(listenFd_.get(), nullptr, nullptr));
    }

private:
    ScopedFd listenFd_;
    uint16_t port_ = 0;
};

ScopedFd acceptUntilStopped(int listenFd, const std::atomic<bool> &stop) {
    pollfd pfd{};
    pfd.fd = listenFd;
    pfd.events = POLLIN;
    while (!stop.load(std::memory_order_acquire)) {
        if (::poll(&pfd, 1, 50) <= 0 || !(pfd.revents & POLLIN)) {
            continue;
        }
        ScopedFd clientFd(::accept(listenFd, nullptr, nullptr));
        if (clientFd.valid()) {
            return clientFd;
        }
    }
    return ScopedFd{};
}

void drainUntilStopped(int clientFd, const std::atomic<bool> &stop) {
    char buf[256];
    pollfd pfd{};
    pfd.fd = clientFd;
    pfd.events = POLLIN;
    while (!stop.load(std::memory_order_acquire)) {
        if (::poll(&pfd, 1, 50) <= 0) {
            continue;
        }
        if (::recv(clientFd, buf, sizeof(buf), 0) <= 0) {
            break;
        }
    }
}

std::string readHttpRequest(int clientFd) {
    std::string req;
    char buf[1024];
    pollfd pfd{};
    pfd.fd = clientFd;
    pfd.events = POLLIN;
    size_t headerEnd = std::string::npos;
    size_t contentLength = 0;

    while (::poll(&pfd, 1, 2000) > 0 && (pfd.revents & POLLIN)) {
        const ssize_t n = ::recv(clientFd, buf, sizeof(buf), 0);
        if (n <= 0) {
            break;
        }
        req.append(buf, static_cast<size_t>(n));
        if (headerEnd == std::string::npos) {
            headerEnd = req.find("\r\n\r\n");
            if (headerEnd != std::string::npos) {
                const std::string headers = req.substr(0, headerEnd);
                const std::string needle = "Content-Length:";
                size_t pos = headers.find(needle);
                if (pos == std::string::npos) {
                    pos = headers.find("content-length:");
                }
                if (pos != std::string::npos) {
                    pos += needle.size();
                    const size_t eol = headers.find("\r\n", pos);
                    const std::string lenStr =
                        hymt::trimWhitespace(headers.substr(pos, eol - pos));
                    contentLength = static_cast<size_t>(std::stoul(lenStr));
                }
            }
        }
        if (headerEnd != std::string::npos &&
            req.size() >= headerEnd + 4 + contentLength) {
            break;
        }
    }
    return req;
}

void sendAll(int clientFd, std::string_view data) {
    size_t sent = 0;
    while (sent < data.size()) {
        const ssize_t n = ::send(clientFd, data.data() + sent,
                                 data.size() - sent, MSG_NOSIGNAL);
        if (n <= 0) {
            break;
        }
        sent += static_cast<size_t>(n);
    }
}

void testHttpPreCancelledRequest(hymt::HttpTranslator &http) {
    using namespace hymt;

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

void testHttpInFlightCancellation(hymt::HttpTranslator &http) {
    using namespace hymt;

    LoopbackListener listener;

    std::atomic<bool> accepted{false};
    std::atomic<bool> stopServer{false};
    std::thread serverThread([&]() {
        ScopedFd clientFd = acceptUntilStopped(listener.fd(), stopServer);
        if (!clientFd.valid()) {
            return;
        }
        accepted.store(true, std::memory_order_release);
        drainUntilStopped(clientFd.get(), stopServer);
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
    cfg.endpoint = listener.endpointUrl();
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

void testHttpReuseAfterCancellation(hymt::HttpTranslator &http) {
    using namespace hymt;

    LoopbackListener listener;

    std::thread serverThread([&listener]() {
        ScopedFd clientFd = listener.accept();
        if (!clientFd.valid()) {
            return;
        }
        char buf[1024];
        (void)::recv(clientFd.get(), buf, sizeof(buf), 0);
        const std::string body =
            R"({"choices":[{"message":{"content":"Hello"}}]})";
        const std::string resp = "HTTP/1.1 200 OK\r\n"
                                 "Content-Type: application/json\r\n"
                                 "Content-Length: " +
                                 std::to_string(body.size()) +
                                 "\r\nConnection: close\r\n\r\n" + body;
        (void)::send(clientFd.get(), resp.data(), resp.size(), 0);
        ::shutdown(clientFd.get(), SHUT_WR);
    });

    RequestConfig cfg;
    cfg.endpoint = listener.endpointUrl();
    cfg.connectTimeoutMs = 1000;
    cfg.timeoutMs = 5000;

    const auto res = http.translate(cfg, "你好");
    serverThread.join();

    assert(res.ok);
    assert(!res.cancelled);
    assert(res.text == "Hello");
}

void testHttpCancellation() {
    hymt::HttpTranslator http;
    testHttpPreCancelledRequest(http);
    testHttpInFlightCancellation(http);
    testHttpReuseAfterCancellation(http);
}

void testResolveApiKey() {
    using namespace hymt;

    constexpr char kEnvName[] = "HYMT_TEST_API_KEY_VAR";
    ::unsetenv(kEnvName);

    assert(resolveApiKey("", "").empty());
    assert(resolveApiKey("  ", kEnvName).empty());
    assert(resolveApiKey("  sk-direct-123  ", kEnvName) == "sk-direct-123");

    ::setenv(kEnvName, "  sk-from-env-456\n", 1);
    assert(resolveApiKey("", kEnvName) == "sk-from-env-456");
    assert(resolveApiKey("sk-direct-123", kEnvName) == "sk-direct-123");
    ::unsetenv(kEnvName);
}

void testHttpAuthHeadersAndStatus() {
    using namespace hymt;

    HttpTranslator http;

    // 1. With API key set: Authorization: Bearer <key> header is sent.
    {
        LoopbackListener listener;
        std::string capturedRequest;
        std::thread serverThread([&]() {
            ScopedFd clientFd = listener.accept();
            if (!clientFd.valid()) {
                return;
            }
            capturedRequest = readHttpRequest(clientFd.get());
            const std::string body =
                R"({"choices":[{"message":{"content":"Authenticated"}}]})";
            const std::string resp = "HTTP/1.1 200 OK\r\n"
                                     "Content-Type: application/json\r\n"
                                     "Content-Length: " +
                                     std::to_string(body.size()) +
                                     "\r\nConnection: close\r\n\r\n" + body;
            sendAll(clientFd.get(), resp);
            ::shutdown(clientFd.get(), SHUT_WR);
        });

        RequestConfig cfg;
        cfg.endpoint = listener.endpointUrl();
        cfg.apiKey = "sk-secret-token";
        cfg.stream = false;
        cfg.connectTimeoutMs = 1000;
        cfg.timeoutMs = 5000;

        const auto res = http.translate(cfg, "你好");
        serverThread.join();

        assert(res.ok);
        assert(res.httpStatus == 200);
        assert(res.text == "Authenticated");
        assert(
            capturedRequest.find("Authorization: Bearer sk-secret-token\r\n") !=
            std::string::npos);
        assert(capturedRequest.find("Accept: text/event-stream") ==
               std::string::npos);
    }

    // 2. With empty API key: Authorization header is omitted.
    {
        LoopbackListener listener;
        std::string capturedRequest;
        std::thread serverThread([&]() {
            ScopedFd clientFd = listener.accept();
            if (!clientFd.valid()) {
                return;
            }
            capturedRequest = readHttpRequest(clientFd.get());
            const std::string body =
                R"({"choices":[{"message":{"content":"Local OK"}}]})";
            const std::string resp = "HTTP/1.1 200 OK\r\n"
                                     "Content-Type: application/json\r\n"
                                     "Content-Length: " +
                                     std::to_string(body.size()) +
                                     "\r\nConnection: close\r\n\r\n" + body;
            sendAll(clientFd.get(), resp);
            ::shutdown(clientFd.get(), SHUT_WR);
        });

        RequestConfig cfg;
        cfg.endpoint = listener.endpointUrl();
        cfg.apiKey.clear();
        cfg.stream = false;
        cfg.connectTimeoutMs = 1000;
        cfg.timeoutMs = 5000;

        const auto res = http.translate(cfg, "你好");
        serverThread.join();

        assert(res.ok);
        assert(res.httpStatus == 200);
        assert(res.text == "Local OK");
        assert(capturedRequest.find("Authorization:") == std::string::npos);
    }

    // 3. HTTP 401/403 sets httpStatus and does not leak API key in error
    // string.
    for (const int code : {401, 403}) {
        LoopbackListener listener;
        std::thread serverThread([&listener, code]() {
            ScopedFd clientFd = listener.accept();
            if (!clientFd.valid()) {
                return;
            }
            (void)readHttpRequest(clientFd.get());
            const std::string body = R"({"error":"invalid_api_key"})";
            const std::string resp = "HTTP/1.1 " + std::to_string(code) +
                                     " Error\r\n"
                                     "Content-Type: application/json\r\n"
                                     "Content-Length: " +
                                     std::to_string(body.size()) +
                                     "\r\nConnection: close\r\n\r\n" + body;
            sendAll(clientFd.get(), resp);
            ::shutdown(clientFd.get(), SHUT_WR);
        });

        RequestConfig cfg;
        cfg.endpoint = listener.endpointUrl();
        cfg.apiKey = "sk-do-not-leak";
        cfg.stream = true;
        cfg.connectTimeoutMs = 1000;
        cfg.timeoutMs = 5000;

        bool sawPartial = false;
        const auto res = http.translate(
            cfg, "你好", {}, [&](std::string_view) { sawPartial = true; });
        serverThread.join();

        assert(!res.ok);
        assert(!res.cancelled);
        assert(res.httpStatus == code);
        assert(!sawPartial);
        assert(res.error.find("sk-do-not-leak") == std::string::npos);
    }
}

void testHttpSseStreamingAndJsonFallback() {
    using namespace hymt;

    HttpTranslator http;

    // 1. Chunked SSE frames split across multiple send() calls.
    {
        LoopbackListener listener;
        std::string capturedRequest;
        std::thread serverThread([&]() {
            ScopedFd clientFd = listener.accept();
            if (!clientFd.valid()) {
                return;
            }
            capturedRequest = readHttpRequest(clientFd.get());
            sendAll(clientFd.get(), "HTTP/1.1 200 OK\r\n"
                                    "Content-Type: text/event-stream\r\n"
                                    "Connection: close\r\n\r\n");

            // Role-only frame and SSE comment should be ignored.
            sendAll(clientFd.get(),
                    ": keep-alive\n"
                    "data: "
                    "{\"choices\":[{\"delta\":{\"role\":\"assistant\"}}]}\n\n");
            std::this_thread::sleep_for(std::chrono::milliseconds(15));

            // Split a single data: JSON line across three separate send()
            // calls.
            sendAll(clientFd.get(), "data: {\"choices\":[");
            std::this_thread::sleep_for(std::chrono::milliseconds(10));
            sendAll(clientFd.get(), "{\"delta\":{\"con");
            std::this_thread::sleep_for(std::chrono::milliseconds(10));
            sendAll(clientFd.get(), "tent\":\"  Hello\"}}]}\n\n");
            std::this_thread::sleep_for(std::chrono::milliseconds(15));

            // Null content frame should be ignored; next delta appends text.
            sendAll(clientFd.get(),
                    "data: {\"choices\":[{\"delta\":{\"content\":null}}]}\r\n"
                    "data: {\"choices\":[{\"delta\":{\"content\":\" "
                    "world!\\n\"}}]}\r\n\r\n");
            std::this_thread::sleep_for(std::chrono::milliseconds(15));

            // Final [DONE] sentinel.
            sendAll(clientFd.get(), "data: [DONE]\n\n");
            ::shutdown(clientFd.get(), SHUT_WR);
        });

        RequestConfig cfg;
        cfg.endpoint = listener.endpointUrl();
        cfg.apiKey = "sk-stream-key";
        cfg.stream = true;
        cfg.connectTimeoutMs = 1000;
        cfg.timeoutMs = 5000;

        std::vector<std::string> partials;
        const auto res =
            http.translate(cfg, "你好世界", {}, [&](std::string_view partial) {
                partials.emplace_back(partial);
            });
        serverThread.join();

        assert(res.ok);
        assert(!res.cancelled);
        assert(res.httpStatus == 200);
        assert(res.text == "Hello world!");
        assert(partials.size() == 2);
        assert(partials[0] == "  Hello");
        assert(partials[1] == "  Hello world!\n");
        assert(capturedRequest.find("Accept: text/event-stream\r\n") !=
               std::string::npos);
        assert(
            capturedRequest.find("Authorization: Bearer sk-stream-key\r\n") !=
            std::string::npos);
        assert(capturedRequest.find("\"stream\":true") != std::string::npos);
    }

    // 2. Fallback to JSON parsing when stream=true but server replies with
    // application/json.
    {
        LoopbackListener listener;
        std::thread serverThread([&]() {
            ScopedFd clientFd = listener.accept();
            if (!clientFd.valid()) {
                return;
            }
            (void)readHttpRequest(clientFd.get());
            const std::string body =
                R"({"choices":[{"message":{"content":"  Fallback JSON  "}}]})";
            const std::string resp = "HTTP/1.1 200 OK\r\n"
                                     "Content-Type: application/json\r\n"
                                     "Content-Length: " +
                                     std::to_string(body.size()) +
                                     "\r\nConnection: close\r\n\r\n" + body;
            sendAll(clientFd.get(), resp);
            ::shutdown(clientFd.get(), SHUT_WR);
        });

        RequestConfig cfg;
        cfg.endpoint = listener.endpointUrl();
        cfg.stream = true;
        cfg.connectTimeoutMs = 1000;
        cfg.timeoutMs = 5000;

        bool sawPartial = false;
        const auto res = http.translate(
            cfg, "你好", {}, [&](std::string_view) { sawPartial = true; });
        serverThread.join();

        assert(res.ok);
        assert(!res.cancelled);
        assert(res.httpStatus == 200);
        assert(res.text == "Fallback JSON");
        assert(!sawPartial);
    }
}

void testHttpSseCancellationAndReuse() {
    using namespace hymt;

    HttpTranslator http;
    LoopbackListener listener;
    std::atomic<bool> stopServer{false};
    std::atomic<bool> cancelFlag{false};

    std::thread serverThread([&]() {
        ScopedFd clientFd = acceptUntilStopped(listener.fd(), stopServer);
        if (!clientFd.valid()) {
            return;
        }
        (void)readHttpRequest(clientFd.get());
        sendAll(clientFd.get(), "HTTP/1.1 200 OK\r\n"
                                "Content-Type: text/event-stream\r\n"
                                "Connection: close\r\n\r\n");

        for (int i = 0; i < 50 && !stopServer.load(std::memory_order_acquire);
             ++i) {
            const std::string frame =
                "data: {\"choices\":[{\"delta\":{\"content\":\"tok\"}}]}\n\n";
            const ssize_t n = ::send(clientFd.get(), frame.data(), frame.size(),
                                     MSG_NOSIGNAL);
            if (n <= 0) {
                break;
            }
            std::this_thread::sleep_for(std::chrono::milliseconds(15));
        }
    });

    RequestConfig cfg;
    cfg.endpoint = listener.endpointUrl();
    cfg.stream = true;
    cfg.connectTimeoutMs = 1000;
    cfg.timeoutMs = 5000;

    int partialCount = 0;
    const auto start = std::chrono::steady_clock::now();
    const auto res = http.translate(
        cfg, "你好",
        [&]() { return cancelFlag.load(std::memory_order_acquire); },
        [&](std::string_view) {
            ++partialCount;
            if (partialCount >= 2) {
                cancelFlag.store(true, std::memory_order_release);
            }
        });
    const auto elapsedMs =
        std::chrono::duration_cast<std::chrono::milliseconds>(
            std::chrono::steady_clock::now() - start)
            .count();

    stopServer.store(true, std::memory_order_release);
    serverThread.join();

    assert(!res.ok);
    assert(res.cancelled);
    assert(partialCount >= 2);
    assert(elapsedMs < 2000);

    // Persistent CURL handle must remain reusable after cancelling an SSE
    // stream.
    testHttpReuseAfterCancellation(http);
}

void testTextHelpers() {
    using namespace hymt;

    assert(containsChinese("今天天气真好"));
    assert(containsChinese("hello世界"));
    assert(!containsChinese("hello world 123!"));
    assert(!containsChinese(""));

    assert(!hasTranslatableText(""));
    assert(!hasTranslatableText("   \t\n"));
    assert(!hasTranslatableText("1234567890"));
    assert(!hasTranslatableText("!@#$%^&*()_+-=[]{}|;':,.<>/?"));
    assert(!hasTranslatableText("，。！？、；：（）"));
    assert(hasTranslatableText("hello"));
    assert(hasTranslatableText("café"));
    assert(hasTranslatableText("你好"));
    assert(hasTranslatableText("hello 123!"));
    assert(hasTranslatableText("こんにちは"));
    assert(hasTranslatableText("안녕하세요"));
    assert(hasTranslatableText("Привет"));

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
}

void testPromptAndJsonHelpers() {
    using namespace hymt;

    assert(buildTranslationPrompt("你好") ==
           "Translate the following text into English. Note that you should "
           "only output the translated result without any additional "
           "explanation: 你好");

    RequestConfig cfg;
    const auto reqJson =
        nlohmann::json::parse(buildChatRequestJson(cfg, "你好"));
    assert(reqJson["model"] == "hy-mt2-1.8b");
    assert(reqJson["stream"] == false);
    assert(reqJson["top_k"] == 20);
    assert(reqJson["messages"].size() == 1);
    assert(reqJson["messages"][0]["role"] == "user");

    RequestConfig streamCfg = cfg;
    streamCfg.stream = true;
    const auto streamReqJson =
        nlohmann::json::parse(buildChatRequestJson(streamCfg, "你好"));
    assert(streamReqJson["stream"] == true);

    const auto okRes = parseChatResponseJson(
        R"({"choices":[{"message":{"content":"  Hello there!\n"}}]})");
    assert(okRes.ok);
    assert(okRes.text == "Hello there!");

    const auto badRes = parseChatResponseJson(R"({"choices":[]})");
    assert(!badRes.ok);
}

void testAuxFormatting() {
    using namespace hymt;

    assert(formatAuxWithPreview("", "Hello") == "EN: Hello");
    assert(formatAuxWithPreview("EN: Old", "New") == "EN: New");
    assert(formatAuxWithPreview("Page 1", "Hello") == "Page 1\nEN: Hello");
    assert(formatAuxWithPreview("Page 1\nEN: Old", "") == "Page 1");

    assert(formatAuxUpWithBuffer("", "今天天气") == "[SRC] 今天天气");
    assert(formatAuxUpWithBuffer("[SRC] 今天", "今天天气") == "[SRC] 今天天气");
    assert(formatAuxUpWithBuffer("jin tian", "今天") == "[SRC] 今天\njin tian");
    assert(formatAuxUpWithBuffer("[SRC] 今天\njin tian", "") == "jin tian");
    assert(formatAuxUpWithBuffer("", "Hello world") == "[SRC] Hello world");
    assert(formatAuxUpWithBuffer("[SRC] Hello", "") == "");
}

void testTranslationCache() {
    using namespace hymt;

    TranslationCache cache(2);
    cache.put("a", "A");
    cache.put("b", "B");
    assert(cache.get("a") == "A");
    cache.put("c", "C");
    assert(!cache.get("b").has_value());
    assert(cache.get("a") == "A");
    assert(cache.get("c") == "C");
}

void testSchedulerPromotesMatchingPreviewOnCommit() {
    using namespace hymt;

    RequestConfig cfg;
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

void testSchedulerDeliversFailedPromotedPreviewAsCommit() {
    using namespace hymt;

    RequestConfig cfg;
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

void testSchedulerQueuesDifferentSourceWithoutPromoting() {
    using namespace hymt;

    RequestConfig cfg;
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

void testSchedulerSkipsPromotionOnConfigChangeAndDropsFailedPreview() {
    using namespace hymt;

    RequestConfig cfg;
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
    assert(sched.finishActive(true).has_value());

    // Stream mode change prevents promotion.
    assert(sched.enqueue(1, "你好", cfg, false));
    assert(sched.beginNext().has_value());
    RequestConfig otherStreamCfg = cfg;
    otherStreamCfg.stream = !cfg.stream;
    assert(sched.enqueue(1, "你好", otherStreamCfg, true));
    assert(sched.hasPending());
    assert(!sched.activeIsCommit());
    assert(sched.finishActive(true).has_value());
    auto fourth = sched.beginNext();
    assert(fourth.has_value());
    assert(fourth->reqCfg.stream == otherStreamCfg.stream);
    assert(sched.finishActive(true).has_value());

    // API key change prevents promotion.
    assert(sched.enqueue(1, "你好", cfg, false));
    assert(sched.beginNext().has_value());
    RequestConfig otherKeyCfg = cfg;
    otherKeyCfg.apiKey = "sk-new-key";
    assert(sched.enqueue(1, "你好", otherKeyCfg, true));
    assert(sched.hasPending());
    assert(!sched.activeIsCommit());
    assert(sched.finishActive(true).has_value());
    auto fifth = sched.beginNext();
    assert(fifth.has_value());
    assert(fifth->reqCfg.apiKey == otherKeyCfg.apiKey);
}

void testTargetLanguagesAndPrompts() {
    using namespace hymt;

    const auto en = resolveTargetLanguage("English");
    assert(en.id == "English");
    assert(en.code == "EN");
    assert(en.promptName == "English");
    assert(en.usesSpaces);

    const auto ja = resolveTargetLanguage("JA");
    assert(ja.id == "Japanese");
    assert(ja.code == "JA");
    assert(ja.promptName == "Japanese");
    assert(!ja.usesSpaces);

    const auto zh = resolveTargetLanguage("SimplifiedChinese");
    assert(zh.id == "SimplifiedChinese");
    assert(zh.code == "ZH");
    assert(zh.promptName == "Simplified Chinese");
    assert(!zh.usesSpaces);
    assert(resolveTargetLanguage("ZH").id == "SimplifiedChinese");

    const auto zhTw = resolveTargetLanguage("TraditionalChinese");
    assert(zhTw.id == "TraditionalChinese");
    assert(zhTw.code == "ZH-TW");
    assert(zhTw.promptName == "Traditional Chinese");
    assert(!zhTw.usesSpaces);
    assert(resolveTargetLanguage("ZH-TW").id == "TraditionalChinese");

    const auto fallback = resolveTargetLanguage("unknown-lang");
    assert(fallback.id == "English");
    assert(fallback.code == "EN");

    assert(nextTargetLanguageId("English") == "Japanese");
    assert(nextTargetLanguageId("Japanese") == "Korean");
    assert(nextTargetLanguageId("Russian") == "SimplifiedChinese");
    assert(nextTargetLanguageId("SimplifiedChinese") == "TraditionalChinese");
    assert(nextTargetLanguageId("TraditionalChinese") == "English");

    assert(buildTranslationPrompt("你好", "Japanese") ==
           "Translate the following text into Japanese. Note that you should "
           "only output the translated result without any additional "
           "explanation: 你好");
    assert(buildTranslationPrompt("Hello", "SimplifiedChinese") ==
           "Translate the following text into Simplified Chinese. Note that "
           "you should only output the translated result without any "
           "additional explanation: Hello");
    assert(buildTranslationPrompt("Hello", "TraditionalChinese") ==
           "Translate the following text into Traditional Chinese. Note that "
           "you should only output the translated result without any "
           "additional explanation: Hello");

    RequestConfig jaCfg;
    jaCfg.targetLanguage = "Japanese";
    const auto reqJson =
        nlohmann::json::parse(buildChatRequestJson(jaCfg, "你好"));
    assert(reqJson["messages"][0]["content"] ==
           buildTranslationPrompt("你好", "Japanese"));

    assert(makeCacheKey("English", "你好") != makeCacheKey("Japanese", "你好"));
    assert(makeCacheKey("SimplifiedChinese", "Hello") !=
           makeCacheKey("TraditionalChinese", "Hello"));
    TranslationCache cache(4);
    cache.put(makeCacheKey("English", "你好"), "Hello");
    cache.put(makeCacheKey("Japanese", "你好"), "こんにちは");
    cache.put(makeCacheKey("SimplifiedChinese", "Hello"), "你好");
    cache.put(makeCacheKey("TraditionalChinese", "Hello"), "你好（繁體）");
    assert(cache.get(makeCacheKey("English", "你好")) == "Hello");
    assert(cache.get(makeCacheKey("Japanese", "你好")) == "こんにちは");
    assert(cache.get(makeCacheKey("SimplifiedChinese", "Hello")) == "你好");
    assert(cache.get(makeCacheKey("TraditionalChinese", "Hello")) ==
           "你好（繁體）");
}

void testEffectiveTargetRouting() {
    using namespace hymt;

    // Default bilingual setup: primary=English, second=SimplifiedChinese.
    assert(resolveEffectiveTarget("今天天气真好", "English",
                                  "SimplifiedChinese", true)
               .id == "English");
    // Mixed Chinese-English with CJK ideographs stays on English.
    assert(resolveEffectiveTarget("使用 React 开发", "English",
                                  "SimplifiedChinese", true)
               .id == "English");
    // Pure English routes to SimplifiedChinese (ZH, usesSpaces=false).
    const auto enToZh = resolveEffectiveTarget("Hello world 123!", "English",
                                               "SimplifiedChinese", true);
    assert(enToZh.id == "SimplifiedChinese");
    assert(enToZh.code == "ZH");
    assert(!enToZh.usesSpaces);

    // Reverse primary/second: primary=SimplifiedChinese, second=English.
    assert(resolveEffectiveTarget("Hello world", "SimplifiedChinese", "English",
                                  true)
               .id == "SimplifiedChinese");
    assert(
        resolveEffectiveTarget("你好世界", "SimplifiedChinese", "English", true)
            .id == "English");
    assert(resolveEffectiveTarget("你好 world", "SimplifiedChinese", "English",
                                  true)
               .id == "English");

    // Non-Latin scripts: Japanese, Korean, Russian.
    assert(resolveEffectiveTarget("こんにちは", "Japanese", "SimplifiedChinese",
                                  true)
               .id == "SimplifiedChinese");
    assert(resolveEffectiveTarget("你好", "Japanese", "SimplifiedChinese", true)
               .id == "Japanese");
    assert(resolveEffectiveTarget("안녕하세요", "Korean", "SimplifiedChinese",
                                  true)
               .id == "SimplifiedChinese");
    assert(resolveEffectiveTarget("Привет мир", "Russian", "SimplifiedChinese",
                                  true)
               .id == "SimplifiedChinese");

    // AutoDirection disabled always routes to primary target.
    assert(resolveEffectiveTarget("Hello world", "English", "SimplifiedChinese",
                                  false)
               .id == "English");
    assert(resolveEffectiveTarget("你好", "SimplifiedChinese", "English", false)
               .id == "SimplifiedChinese");

    // Same primary and second target returns primary cleanly.
    assert(
        resolveEffectiveTarget("Hello world", "English", "English", true).id ==
        "English");
}

void testSchedulerTargetLanguageIsolation() {
    using namespace hymt;

    RequestConfig enCfg;
    enCfg.targetLanguage = "English";
    RequestConfig jaCfg = enCfg;
    jaCfg.targetLanguage = "Japanese";

    TranslationScheduler<int> sched;
    assert(sched.enqueue(1, "你好", enCfg, false));
    assert(sched.beginNext().has_value());

    // Different target language must not promote an in-flight English preview.
    assert(sched.enqueue(1, "你好", jaCfg, true));
    assert(sched.hasPending());
    assert(!sched.activeIsCommit());

    auto firstDone = sched.finishActive(true);
    assert(firstDone.has_value());
    assert(!firstDone->commitOnDone);
    assert(firstDone->reqCfg.targetLanguage == "English");

    auto second = sched.beginNext();
    assert(second.has_value());
    assert(second->commitOnDone);
    assert(second->reqCfg.targetLanguage == "Japanese");
    assert(sched.finishActive(true).has_value());
}

void testDynamicAuxAndBufferHints() {
    using namespace hymt;

    assert(formatBufferHintLegend("English") ==
           "Enter: EN | Shift+Enter: Raw | Esc: Clear");
    assert(formatBufferHintLegend("Japanese") ==
           "Enter: JA | Shift+Enter: Raw | Esc: Clear");
    assert(formatBufferHintLegend("SimplifiedChinese") ==
           "Enter: ZH | Shift+Enter: Raw | Esc: Clear");
    assert(formatBufferHintLegend("TraditionalChinese") ==
           "Enter: ZH-TW | Shift+Enter: Raw | Esc: Clear");

    const std::string withHints =
        formatAuxWithPreview("Page 1", "Hello", "English", true);
    assert(withHints ==
           "Page 1\nEN: Hello\nEnter: EN | Shift+Enter: Raw | Esc: Clear");

    // Switching language replaces previous language prefix and hint legend.
    const std::string switched =
        formatAuxWithPreview(withHints, "こんにちは", "Japanese", true);
    assert(switched ==
           "Page 1\nJA: こんにちは\nEnter: JA | Shift+Enter: Raw | Esc: Clear");

    // Bidirectional switch to SimplifiedChinese strips previous lines cleanly.
    const std::string toZh =
        formatAuxWithPreview(switched, "你好", "SimplifiedChinese", true);
    assert(toZh ==
           "Page 1\nZH: 你好\nEnter: ZH | Shift+Enter: Raw | Esc: Clear");

    // Clearing preview and hints restores Rime's original auxDown text.
    assert(formatAuxWithPreview(toZh, "", "SimplifiedChinese", false) ==
           "Page 1");
    assert(stripAuxPreview(toZh) == "Page 1");
}

void testChineseInputMethodDetection() {
    using namespace hymt;

    assert(isChineseInputMethod("zh_CN", "pinyin"));
    assert(isChineseInputMethod("zh-Hans", "rime"));
    assert(isChineseInputMethod("ZH", "shuangpin"));
    assert(isChineseInputMethod("", "rime"));
    assert(!isChineseInputMethod("en", "keyboard-us"));
    assert(!isChineseInputMethod("ja", "mozc"));
    assert(!isChineseInputMethod("", "keyboard-us"));
}

void testPanelStateLifecycle() {
    using namespace hymt;

    // 1. Focus loss pauses transient preview/commit state while preserving
    // sentenceBuffer; input reset clears all state and strips plugin panel
    // text.
    PanelState state;
    state.sentenceBuffer = "今天天气";
    state.beginPreview("今天天气", "...");
    auto rendered = state.renderPanel("jin tian", "Page 1", "English", true);
    assert(rendered.auxUp == "[SRC] 今天天气\njin tian");
    assert(rendered.auxDown ==
           "Page 1\nEN: ...\nEnter: EN | Shift+Enter: Raw | Esc: Clear");

    // Rime repaint during in-flight or offline preview preserves buffer and
    // status.
    state.setPreviewResult("今天天气", "(offline - Shift+Enter: raw)");
    auto repainted = state.renderPanel("jin tian", "Page 2", "English", true);
    assert(repainted.auxUp == "[SRC] 今天天气\njin tian");
    assert(repainted.auxDown ==
           "Page 2\nEN: (offline - Shift+Enter: raw)\nEnter: EN | Shift+Enter: "
           "Raw | Esc: Clear");

    // Focus-out clears transient preview/commit state while keeping buffer.
    state.clearTransient();
    assert(state.sentenceBuffer == "今天天气");
    assert(state.activePreviewSource.empty());
    assert(state.pendingCommitSource.empty());
    assert(state.statusText.empty());
    // When focus returns, the preserved buffer can immediately resume preview.
    state.beginPreview("今天天气", "The weather today");
    auto restored = state.renderPanel("jin tian", "Page 2", "English", true);
    assert(restored.auxUp == "[SRC] 今天天气\njin tian");
    assert(restored.auxDown ==
           "Page 2\nEN: The weather today\nEnter: EN | Shift+Enter: Raw | Esc: "
           "Clear");

    // Reset clears everything including sentenceBuffer.
    state.beginCommit("今天天气");
    state.clearAll();
    assert(state.sentenceBuffer.empty());
    assert(state.activePreviewSource.empty());
    assert(state.pendingCommitSource.empty());
    assert(state.statusText.empty());
    auto clearedReset =
        state.renderPanel(restored.auxUp, restored.auxDown, "English", true);
    assert(clearedReset.auxUp == "jin tian");
    assert(clearedReset.auxDown == "Page 2");

    // 2. Manual Ctrl+T when AutoTranslate is off: keeps "translating..." while
    //    in flight, then clears on cancel or subsequent repaint after failure.
    PanelState manual;
    manual.beginCommit("你好");
    auto inFlight = manual.renderPanel("", "Page 1", "English", false);
    assert(inFlight.auxUp.empty());
    assert(inFlight.auxDown == "Page 1\nEN: translating...");

    assert(manual.cancelCommit());
    assert(!manual.cancelCommit());
    auto afterCancel =
        manual.renderPanel("", inFlight.auxDown, "English", false);
    assert(afterCancel.auxDown == "Page 1");

    manual.beginCommit("你好");
    manual.setCommitFailure("(offline)");
    // On subsequent UI update with AutoTranslate off and no commit in flight,
    // stale EN: status is stripped.
    auto afterFailureRepaint =
        manual.renderPanel("", "Page 1\nEN: (offline)", "English", false);
    assert(afterFailureRepaint.auxDown == "Page 1");

    // 3. Commit failure with active buffer suppresses duplicate hint legend.
    PanelState bufferedErr;
    bufferedErr.sentenceBuffer = "你好";
    bufferedErr.beginCommit("你好");
    TranslationResult timeoutRes;
    timeoutRes.errorKind = TranslationErrorKind::Timeout;
    bufferedErr.setCommitFailure(formatCommitError(timeoutRes, true));
    assert(!bufferedErr.shouldShowBufferHints());
    auto errPanel = bufferedErr.renderPanel("", "", "English", true);
    assert(errPanel.auxUp == "[SRC] 你好");
    assert(errPanel.auxDown ==
           "EN: (timeout; Enter: retry, Shift+Enter: raw, Esc: clear)");
}

void testErrorClassificationAndFormatting() {
    using namespace hymt;

    // parseChatResponseJson sets InvalidResponse on all malformed inputs.
    for (std::string_view bad : {
             std::string_view("not-json"),
             std::string_view(R"({"choices":[]})"),
             std::string_view(R"({"choices":[{"message":{}}]})"),
             std::string_view(R"({"choices":[{"message":{"content":"   "}}]})"),
         }) {
        const auto res = parseChatResponseJson(bad);
        assert(!res.ok);
        assert(res.errorKind == TranslationErrorKind::InvalidResponse);
    }

    HttpTranslator http;

    // 1. Unreachable (closed loopback port).
    {
        uint16_t closedPort = 0;
        {
            LoopbackListener tmp;
            closedPort = tmp.port();
        }
        RequestConfig cfg;
        cfg.endpoint = "http://127.0.0.1:" + std::to_string(closedPort) +
                       "/v1/chat/completions";
        cfg.connectTimeoutMs = 500;
        cfg.timeoutMs = 1000;
        const auto res = http.translate(cfg, "你好");
        assert(!res.ok);
        assert(res.errorKind == TranslationErrorKind::Unreachable);
        assert(formatPreviewError(res, false) == "(offline)");
        assert(formatPreviewError(res, true) == "(offline - Shift+Enter: raw)");
        assert(formatCommitError(res, true) ==
               "(offline; Enter: retry, Shift+Enter: raw, Esc: clear)");
        assert(formatCommitError(res, true).size() < 60);
    }

    // 2. Timeout.
    {
        LoopbackListener listener;
        std::atomic<bool> stopServer{false};
        std::thread serverThread([&]() {
            ScopedFd clientFd = acceptUntilStopped(listener.fd(), stopServer);
            if (clientFd.valid()) {
                drainUntilStopped(clientFd.get(), stopServer);
            }
        });
        RequestConfig cfg;
        cfg.endpoint = listener.endpointUrl();
        cfg.connectTimeoutMs = 500;
        cfg.timeoutMs = 150;
        const auto res = http.translate(cfg, "你好");
        stopServer.store(true, std::memory_order_release);
        serverThread.join();
        assert(!res.ok);
        assert(res.errorKind == TranslationErrorKind::Timeout);
        assert(formatPreviewError(res, false) == "(timeout)");
        assert(formatCommitError(res, true) ==
               "(timeout; Enter: retry, Shift+Enter: raw, Esc: clear)");
        assert(formatCommitError(res, true).size() < 60);
    }

    // 3. HTTP 503 (ServerLoading), HTTP 404 (HttpError), and HTTP 200 bad JSON.
    auto runStaticResponse = [&](const std::string &statusLine,
                                 const std::string &body) {
        LoopbackListener listener;
        std::thread serverThread([&]() {
            ScopedFd clientFd = listener.accept();
            if (!clientFd.valid()) {
                return;
            }
            char buf[1024];
            (void)::recv(clientFd.get(), buf, sizeof(buf), 0);
            const std::string resp =
                statusLine +
                "\r\nContent-Type: application/json\r\nContent-Length: " +
                std::to_string(body.size()) + "\r\nConnection: close\r\n\r\n" +
                body;
            (void)::send(clientFd.get(), resp.data(), resp.size(), 0);
            ::shutdown(clientFd.get(), SHUT_WR);
        });
        RequestConfig cfg;
        cfg.endpoint = listener.endpointUrl();
        cfg.connectTimeoutMs = 1000;
        cfg.timeoutMs = 3000;
        const auto res = http.translate(cfg, "你好");
        serverThread.join();
        return res;
    };

    {
        const auto res = runStaticResponse("HTTP/1.1 503 Service Unavailable",
                                           R"({"error":"loading model"})");
        assert(!res.ok);
        assert(res.errorKind == TranslationErrorKind::ServerLoading);
        assert(res.httpStatus == 503);
        assert(formatPreviewError(res, false) == "(model loading)");
        assert(formatPreviewError(res, true) ==
               "(model loading - Shift+Enter: raw)");
        assert(formatCommitError(res, true) ==
               "(model loading; Enter: retry, Shift+Enter: raw, Esc: clear)");
        assert(formatCommitError(res, true).size() < 60);
    }
    {
        const auto res = runStaticResponse("HTTP/1.1 404 Not Found",
                                           R"({"error":"not found"})");
        assert(!res.ok);
        assert(res.errorKind == TranslationErrorKind::HttpError);
        assert(res.httpStatus == 404);
        assert(formatPreviewError(res, false) == "(HTTP 404)");
        assert(formatCommitError(res, true) ==
               "(HTTP 404; Enter: retry, Shift+Enter: raw, Esc: clear)");
        assert(formatCommitError(res, true).size() < 60);
    }
    {
        const auto res = runStaticResponse("HTTP/1.1 200 OK", "{bad json");
        assert(!res.ok);
        assert(res.errorKind == TranslationErrorKind::InvalidResponse);
        assert(formatPreviewError(res, false) == "(bad response)");
        assert(formatCommitError(res, true) ==
               "(bad response; Enter: retry, Shift+Enter: raw, Esc: clear)");
        assert(formatCommitError(res, true).size() < 60);
    }
}

} // namespace

int main() {
    testTextHelpers();
    testPromptAndJsonHelpers();
    testResolveApiKey();
    testAuxFormatting();
    testTranslationCache();
    testHttpCancellation();
    testHttpAuthHeadersAndStatus();
    testHttpSseStreamingAndJsonFallback();
    testHttpSseCancellationAndReuse();
    testSchedulerPromotesMatchingPreviewOnCommit();
    testSchedulerDeliversFailedPromotedPreviewAsCommit();
    testSchedulerQueuesDifferentSourceWithoutPromoting();
    testSchedulerSkipsPromotionOnConfigChangeAndDropsFailedPreview();
    testTargetLanguagesAndPrompts();
    testEffectiveTargetRouting();
    testSchedulerTargetLanguageIsolation();
    testDynamicAuxAndBufferHints();
    testChineseInputMethodDetection();
    testPanelStateLifecycle();
    testErrorClassificationAndFormatting();
    return 0;
}
