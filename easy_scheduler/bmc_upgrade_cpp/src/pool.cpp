#include "../include/pool.h"
#include <iostream>

namespace bmc
{

    ThreadPool::ThreadPool(int num_threads, int task_timeout_ms)
        : task_timeout_ms_(task_timeout_ms)
    {
        for (int i = 0; i < num_threads; i++)
        {
            workers_.emplace_back(&ThreadPool::worker_loop, this);
        }
    }

    ThreadPool::~ThreadPool()
    {
        {
            std::lock_guard<std::mutex> lock(mutex_);
            stop_ = true;
        }
        cv_.notify_all();
        for (auto &worker : workers_)
        {
            if (worker.joinable())
            {
                worker.join();
            }
        }
    }

    bool ThreadPool::submit(Task task)
    {
        {
            std::lock_guard<std::mutex> lock(mutex_);
            if (stop_)
            {
                return false;
            }
            tasks_.push(std::move(task));
        }
        cv_.notify_one();
        return true;
    }

    int ThreadPool::active_count() const
    {
        std::lock_guard<std::mutex> lock(mutex_);
        return active_count_;
    }

    void ThreadPool::worker_loop()
    {
        while (true)
        {
            Task task;
            {
                std::unique_lock<std::mutex> lock(mutex_);
                cv_.wait(lock, [this]()
                         { return stop_ || !tasks_.empty(); });

                if (stop_ && tasks_.empty())
                {
                    return;
                }

                task = std::move(tasks_.front());
                tasks_.pop();
                active_count_++;
            }

            // 执行任务
            std::string result;
            bool success = true;
            try
            {
                result = task.func();
            }
            catch (const std::exception &e)
            {
                result = e.what();
                success = false;
            }

            // 回调结果
            if (task.apply)
            {
                task.apply(task.id, result, success);
            }

            // 更新活跃计数
            {
                std::lock_guard<std::mutex> lock(mutex_);
                active_count_--;
            }
        }
    }

} // namespace bmc