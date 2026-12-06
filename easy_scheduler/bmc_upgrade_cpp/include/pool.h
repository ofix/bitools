#pragma once
#include <functional>
#include <vector>
#include <queue>
#include <thread>
#include <mutex>
#include <condition_variable>
#include <future>
#include <string>

namespace bmc
{

    // 任务 ID
    using TaskId = std::string;

    // 任务函数：返回字符串结果或错误信息
    using TaskFn = std::function<std::string()>;

    // 结果回调
    using ApplyFn = std::function<void(TaskId, std::string, bool)>;

    // 一个可投递的任务
    struct Task
    {
        TaskId id;
        TaskFn func;
        ApplyFn apply;
    };

    // 固定线程数的任务池
    class ThreadPool
    {
    public:
        ThreadPool(int num_threads, int task_timeout_ms = 3000);
        ~ThreadPool();

        // 投递任务，非阻塞
        bool submit(Task task);

        // 获取当前活跃任务数
        int active_count() const;

    private:
        void worker_loop();

        std::vector<std::thread> workers_;
        std::queue<Task> tasks_;
        mutable std::mutex mutex_;
        std::condition_variable cv_;
        bool stop_ = false;
        int task_timeout_ms_;
        int active_count_ = 0;
    };

} // namespace bmc