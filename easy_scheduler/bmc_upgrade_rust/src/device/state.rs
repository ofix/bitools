//! 单台设备的状态与流转规则。

use std::time::{Duration, Instant};

#[derive(Debug, Clone, PartialEq)]
pub enum State {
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
    Unreachable,
}

#[derive(Debug, Clone)]
pub struct Session {
    pub token: String,
    pub cookie: String,
}

#[derive(Debug)]
pub struct Device {
    pub id: String,
    pub addr: String,
    pub state: State,
    pub session: Option<Session>,
    pub progress: u8,
    pub fail_count: u32,
    pub next_run_at: Instant,
    pub in_flight: bool,
    pub in_flight_at: Instant,
}

pub const MAX_FAIL: u32 = 3;

impl Device {
    pub fn new(id: impl Into<String>, addr: impl Into<String>) -> Self {
        Self {
            id: id.into(),
            addr: addr.into(),
            state: State::PendingLogin,
            session: None,
            progress: 0,
            fail_count: 0,
            next_run_at: Instant::now(),
            in_flight: false,
            in_flight_at: Instant::now(),
        }
    }

    /// 判断当前是否可以投递任务。
    pub fn can_run(&mut self, now: Instant) -> bool {
        matches!(
            self.state,
            State::PendingLogin

                | State::PendingUpload
                | State::PendingTrigger
                | State::Monitoring
                | State::PendingSwitch
        ) && {
            if self.in_flight {
                if now.duration_since(self.in_flight_at) > Duration::from_secs(30) {
                    self.in_flight = false;
                    self.fail_count += 1;
                    false
                } else {
                    false
                }
            } else {
                now >= self.next_run_at
            }
        }
    }

    pub fn begin_task(&mut self, now: Instant) {
        self.in_flight = true;
        self.in_flight_at = now;
    }

    /// 任务结束，推进状态。
    pub fn finish_task(&mut self, err: Option<anyhow::Error>, next: State, interval: Duration, now: Instant) {
        self.in_flight = false;
        if let Some(e) = err {
            self.fail_count += 1;
            if self.fail_count >= MAX_FAIL {
                self.state = if e.to_string().contains("timeout") {
                    State::Unreachable
                } else {
                    State::Failed
                };
                return;
            }
            self.next_run_at = now + Duration::from_secs(2);
            return;
        }
        self.fail_count = 0;
        self.state = next;
        self.next_run_at = now + interval;
    }
}