#pragma once
#include <string>
#include <chrono>

namespace bmc
{

    enum class State
    {
        PendingLogin,
        LoggingIn,
        PendingUpload,
        Uploading,
        PendingTrigger,
        Monitoring,
        PendingSwitch,
        Switching,
        Done,
        Failed,
        Unreachable
    };

    struct Session
    {
        std::string token;
        std::string cookie;
    };

    struct Device
    {
        std::string id;
        std::string addr;
        State state = State::PendingLogin;
        Session session;
        int progress = 0;
        int fail_count = 0;
        std::chrono::steady_clock::time_point next_run_at;
        bool in_flight = false;
        std::chrono::steady_clock::time_point in_flight_at;

        Device(const std::string &id, const std::string &addr);

        // 判断是否可以执行任务
        bool can_run(std::chrono::steady_clock::time_point now) const;

        // 标记任务开始
        void begin_task(std::chrono::steady_clock::time_point now);

        // 任务结束，推进状态
        void finish_task(bool success, State next,
                         std::chrono::seconds interval,
                         std::chrono::steady_clock::time_point now);
    };

} // namespace bmc