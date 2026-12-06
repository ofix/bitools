#include "../include/device.h"

namespace bmc
{

    Device::Device(const std::string &id, const std::string &addr)
        : id(id), addr(addr), next_run_at(std::chrono::steady_clock::now()) {}

    bool Device::can_run(std::chrono::steady_clock::time_point now) const
    {
        // 任务正在执行中
        if (in_flight)
        {
            return false;
        }
        // 还未到下次执行时间
        if (now < next_run_at)
        {
            return false;
        }
        // 已完成或失败
        if (state == State::Done || state == State::Failed || state == State::Unreachable)
        {
            return false;
        }
        return true;
    }

    void Device::begin_task(std::chrono::steady_clock::time_point now)
    {
        in_flight = true;
        in_flight_at = now;
    }

    void Device::finish_task(bool success, State next,
                             std::chrono::seconds interval,
                             std::chrono::steady_clock::time_point now)
    {
        in_flight = false;

        if (success)
        {
            state = next;
            fail_count = 0;
        }
        else
        {
            fail_count++;
            if (fail_count >= 3)
            {
                state = State::Failed;
                return;
            }
        }

        next_run_at = now + interval;
    }

} // namespace bmc