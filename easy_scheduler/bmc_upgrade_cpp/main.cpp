#include "manager.h"
#include "transport.h"
#include <iostream>
#include <thread>
#include <chrono>

using namespace bmc;

// 业务实现
class BMCBuilder : public TaskBuilder
{
public:
    BMCBuilder() : client_(std::make_shared<HttpClient>(3000, true)) {}

    std::future<Session> login(const Device &d) override
    {
        Request req;
        req.method = "POST";
        req.url = d.addr + "/login";
        auto resp = client_->do_request(req);
        return std::async(std::launch::async, [resp]() -> Session
                          {
            auto r = resp.get();
            Session s;
            s.token = "mock";  // 实际应解析 r.body
            return s; });
    }

    std::future<void> upload(const Device &d) override
    {
        Request req;
        req.method = "POST";
        req.url = d.addr + "/upload";
        req.headers["Authorization"] = d.session.token;
        return client_->do_request(req).then([](Response r) {});
    }

    std::future<void> trigger(const Device &d) override
    {
        Request req;
        req.method = "POST";
        req.url = d.addr + "/trigger";
        req.headers["Authorization"] = d.session.token;
        return client_->do_request(req).then([](Response r) {});
    }

    std::future<int> query(const Device &d) override
    {
        Request req;
        req.method = "GET";
        req.url = d.addr + "/progress";
        req.headers["Authorization"] = d.session.token;
        return client_->do_request(req).then([&d](Response r)
                                             { return std::min(100, d.progress + 10); });
    }

    std::future<void> switch_bmc(const Device &d) override
    {
        Request req;
        req.method = "POST";
        req.url = d.addr + "/switch";
        req.headers["Authorization"] = d.session.token;
        return client_->do_request(req).then([](Response r) {});
    }

private:
    std::shared_ptr<HttpClient> client_;
};

int main()
{
    const int NUM_DEVICES = 1000;
    const int WORKERS = 50;
    const int TICK_MS = 200;

    auto builder = std::make_shared<BMCBuilder>();
    Manager mgr(WORKERS, TICK_MS, builder);

    for (int i = 0; i < NUM_DEVICES; i++)
    {
        char buf[32];
        snprintf(buf, sizeof(buf), "bmc-%03d", i);
        mgr.add_device(buf, "http://127.0.0.1:8080");
    }

    std::thread t([&mgr]()
                  { mgr.run(); });

    // 主线程打印进度
    while (true)
    {
        std::this_thread::sleep_for(std::chrono::seconds(1));
        auto snap = mgr.snapshot();
        int done = 0, failed = 0;
        for (const auto &d : snap)
        {
            if (d.state == State::Done)
                done++;
            if (d.state == State::Failed || d.state == State::Unreachable)
                failed++;
        }
        std::cout << "Done: " << done << ", Failed: " << failed << std::endl;
        if (done + failed >= NUM_DEVICES)
            break;
    }

    mgr.stop();
    t.join();
    return 0;
}