#pragma once
#include <map>
#include <vector>
#include <mutex>
#include <memory>
#include "device.h"
#include "pool.h"

namespace bmc
{

    // 业务方需要实现的接口
    class TaskBuilder
    {
    public:
        virtual ~TaskBuilder() = default;
        virtual std::future<Session> login(const Device &d) = 0;
        virtual std::future<void> upload(const Device &d) = 0;
        virtual std::future<void> trigger(const Device &d) = 0;
        virtual std::future<int> query(const Device &d) = 0;
        virtual std::future<void> switch_bmc(const Device &d) = 0;
    };

    // 设备调度器
    class Manager
    {
    public:
        Manager(int workers, int tick_ms, std::shared_ptr<TaskBuilder> builder);
        ~Manager();

        // 注册设备
        void add_device(const std::string &id, const std::string &addr);

        // 启动调度循环（阻塞）
        void run();

        // 停止调度
        void stop();

        // 获取快照
        std::vector<Device> snapshot() const;

    private:
        void dispatch();

        std::map<std::string, Device> devices_;
        mutable std::mutex mutex_;
        std::shared_ptr<ThreadPool> pool_;
        std::shared_ptr<TaskBuilder> builder_;
        int tick_ms_;
        bool stop_ = false;
    };

} // namespace bmc