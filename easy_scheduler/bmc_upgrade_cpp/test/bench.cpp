/**
 * C++ 性能测试脚本
 * 压测完整升级流程：1000 设备、50 并发
 * 用法：./build/bench_upgrade
 */

#include "../include/manager.h"
#include "../include/transport.h"
#include <iostream>
#include <thread>
#include <chrono>
#include <cstdio>

using namespace bmc;

// 业务实现
class BenchBMC : public TaskBuilder
{
public:
    BenchBMC() : client_(std::make_shared<HttpClient>(3000, true)) {}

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
             s.token = "mock";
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
    const std::string MOCK_ADDR = "http://127.0.0.1:8080";

    std::cout << "Starting benchmark: " << NUM_DEVICES
              << " devices, " << WORKERS << " workers" << std::endl;

    auto builder = std::make_shared<BenchBMC>();
    Manager mgr(WORKERS, TICK_MS, builder);

    // 注册设备
    for (int i = 0; i < NUM_DEVICES; i++)
    {
        char buf[32];
        snprintf(buf, sizeof(buf), "bmc-%03d", i);
        mgr.add_device(buf, MOCK_ADDR);
    }

    auto start = std::chrono::steady_clock::now();
    std::thread t([&mgr]()
                  { mgr.run(); });

    // 轮询等待完成
    const int TIMEOUT_SEC = 60;
    const int POLL_MS = 500;

    while (true)
    {
        std::this_thread::sleep_for(std::chrono::milliseconds(POLL_MS));

        auto snap = mgr.snapshot();
        int done = 0, failed = 0;
        for (const auto &d : snap)
        {
            if (d.state == State::Done)
                done++;
            if (d.state == State::Failed || d.state == State::Unreachable)
                failed++;
        }

        if (done + failed >= NUM_DEVICES)
        {
            auto elapsed = std::chrono::duration_cast<std::chrono::milliseconds>(
                std::chrono::steady_clock::now() - start);
            std::cout << "Completed: " << done
                      << ", Failed: " << failed
                      << ", Elapsed: " << elapsed.count() << "ms" << std::endl;
            mgr.stop();
            t.join();
            return 0;
        }

        // 超时保护
        auto elapsed = std::chrono::duration_cast<std::chrono::seconds>(
            std::chrono::steady_clock::now() - start);
        if (elapsed.count() > TIMEOUT_SEC)
        {
            std::cerr << "Benchmark timeout!" << std::endl;
            mgr.stop();
            t.join();
            return 1;
        }
    }
}