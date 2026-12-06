#include "../include/manager.h"
#include <iostream>
#include <thread>
#include <chrono>

namespace bmc
{

    Manager::Manager(int workers, int tick_ms, std::shared_ptr<TaskBuilder> builder)
        : pool_(std::make_shared<ThreadPool>(workers)),
          builder_(builder),
          tick_ms_(tick_ms) {}

    Manager::~Manager()
    {
        stop();
    }

    void Manager::add_device(const std::string &id, const std::string &addr)
    {
        std::lock_guard<std::mutex> lock(mutex_);
        devices_.emplace(id, Device(id, addr));
    }

    void Manager::run()
    {
        stop_ = false;

        while (!stop_)
        {
            dispatch();
            std::this_thread::sleep_for(std::chrono::milliseconds(tick_ms_));
        }
    }

    void Manager::stop()
    {
        stop_ = true;
    }

    std::vector<Device> Manager::snapshot() const
    {
        std::lock_guard<std::mutex> lock(mutex_);
        std::vector<Device> result;
        result.reserve(devices_.size());
        for (const auto &[id, dev] : devices_)
        {
            result.push_back(dev);
        }
        return result;
    }

    void Manager::dispatch()
    {
        auto now = std::chrono::steady_clock::now();
        std::lock_guard<std::mutex> lock(mutex_);

        for (auto &[id, device] : devices_)
        {
            if (!device.can_run(now))
            {
                continue;
            }

            device.begin_task(now);

            // 根据状态创建任务
            Task task;
            task.id = id;

            switch (device.state)
            {
            case State::PendingLogin:
            {
                Device dev_copy = device;
                auto builder = builder_;
                task.func = [dev_copy, builder]() -> std::string
                {
                    auto session = builder->login(dev_copy).get();
                    return session.token;
                };
                task.apply = [this](TaskId tid, std::string result, bool success)
                {
                    std::lock_guard<std::mutex> l(mutex_);
                    auto &dev = devices_[tid];
                    if (success)
                    {
                        dev.session.token = result;
                        dev.finish_task(true, State::PendingUpload,
                                        std::chrono::seconds(0),
                                        std::chrono::steady_clock::now());
                    }
                    else
                    {
                        dev.finish_task(false, State::PendingLogin,
                                        std::chrono::seconds(1),
                                        std::chrono::steady_clock::now());
                    }
                };
                break;
            }

            case State::PendingUpload:
            {
                Device dev_copy = device;
                auto builder = builder_;
                task.func = [dev_copy, builder]() -> std::string
                {
                    builder->upload(dev_copy).get();
                    return "ok";
                };
                task.apply = [this](TaskId tid, std::string result, bool success)
                {
                    std::lock_guard<std::mutex> l(mutex_);
                    auto &dev = devices_[tid];
                    dev.finish_task(success, State::PendingTrigger,
                                    std::chrono::seconds(0),
                                    std::chrono::steady_clock::now());
                };
                break;
            }

            case State::PendingTrigger:
            {
                Device dev_copy = device;
                auto builder = builder_;
                task.func = [dev_copy, builder]() -> std::string
                {
                    builder->trigger(dev_copy).get();
                    return "ok";
                };
                task.apply = [this](TaskId tid, std::string result, bool success)
                {
                    std::lock_guard<std::mutex> l(mutex_);
                    auto &dev = devices_[tid];
                    dev.finish_task(success, State::Monitoring,
                                    std::chrono::seconds(1),
                                    std::chrono::steady_clock::now());
                };
                break;
            }

            case State::Monitoring:
            {
                Device dev_copy = device;
                auto builder = builder_;
                task.func = [dev_copy, builder]() -> std::string
                {
                    int progress = builder->query(dev_copy).get();
                    return std::to_string(progress);
                };
                task.apply = [this](TaskId tid, std::string result, bool success)
                {
                    std::lock_guard<std::mutex> l(mutex_);
                    auto &dev = devices_[tid];
                    if (success)
                    {
                        int progress = std::stoi(result);
                        dev.progress = progress;
                        if (progress >= 100)
                        {
                            dev.finish_task(true, State::PendingSwitch,
                                            std::chrono::seconds(0),
                                            std::chrono::steady_clock::now());
                        }
                        else
                        {
                            dev.finish_task(true, State::Monitoring,
                                            std::chrono::seconds(1),
                                            std::chrono::steady_clock::now());
                        }
                    }
                    else
                    {
                        dev.finish_task(false, State::Monitoring,
                                        std::chrono::seconds(2),
                                        std::chrono::steady_clock::now());
                    }
                };
                break;
            }

            case State::PendingSwitch:
            {
                Device dev_copy = device;
                auto builder = builder_;
                task.func = [dev_copy, builder]() -> std::string
                {
                    builder->switch_bmc(dev_copy).get();
                    return "ok";
                };
                task.apply = [this](TaskId tid, std::string result, bool success)
                {
                    std::lock_guard<std::mutex> l(mutex_);
                    auto &dev = devices_[tid];
                    dev.finish_task(success, State::Done,
                                    std::chrono::seconds(0),
                                    std::chrono::steady_clock::now());
                };
                break;
            }

            default:
                continue;
            }

            pool_->submit(std::move(task));
        }
    }

} // namespace bmc