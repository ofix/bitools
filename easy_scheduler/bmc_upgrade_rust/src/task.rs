use std::time::Duration;
use crate::state::{Device, State};

/// Task trait：所有任务必须实现
pub trait Task: Send {
    fn execute(&mut self) -> Result<String, String>;
    fn next_state(&self) -> State;
    fn fail_state(&self) -> State { State::Failed }
    fn retry_interval(&self) -> Duration { Duration::from_secs(1) }
    fn success_interval(&self) -> Duration { Duration::from_millis(0) }
    fn on_success(&mut self, _result: &str) {}
}

/// LoginTask
pub struct LoginTask {
    pub device: Device,
    pub builder: Box<dyn Builder>,
}

impl Task for LoginTask {
    fn execute(&mut self) -> Result<String, String> {
        self.builder.login(&self.device)
    }

    fn next_state(&self) -> State { State::PendingUpload }
    fn fail_state(&self) -> State { State::PendingLogin }

    fn on_success(&mut self, result: &str) {
        self.device.session = Some(result.to_string());
    }
}

/// UploadTask
pub struct UploadTask {
    pub device: Device,
    pub builder: Box<dyn Builder>,
}

impl Task for UploadTask {
    fn execute(&mut self) -> Result<String, String> {
        self.builder.upload(&self.device)
    }

    fn next_state(&self) -> State { State::PendingTrigger }
}

/// TriggerTask
pub struct TriggerTask {
    pub device: Device,
    pub builder: Box<dyn Builder>,
}

impl Task for TriggerTask {
    fn execute(&mut self) -> Result<String, String> {
        self.builder.trigger(&self.device)
    }

    fn next_state(&self) -> State { State::Monitoring }
    fn success_interval(&self) -> Duration { Duration::from_secs(1) }
}

/// MonitorTask
pub struct MonitorTask {
    pub device: Device,
    pub builder: Box<dyn Builder>,
}

impl Task for MonitorTask {
    fn execute(&mut self) -> Result<String, String> {
        self.builder.query(&self.device)
    }

    fn next_state(&self) -> State {
        if self.device.progress >= 100 {
            State::PendingSwitch
        } else {
            State::Monitoring
        }
    }

    fn success_interval(&self) -> Duration { Duration::from_secs(1) }
    fn retry_interval(&self) -> Duration { Duration::from_secs(2) }

    fn on_success(&mut self, result: &str) {
        self.device.progress = result.parse().unwrap_or(0);
    }
}

/// SwitchTask
pub struct SwitchTask {
    pub device: Device,
    pub builder: Box<dyn Builder>,
}

impl Task for SwitchTask {
    fn execute(&mut self) -> Result<String, String> {
        self.builder.switch_bmc(&self.device)
    }

    fn next_state(&self) -> State { State::Done }
}

/// Builder trait
pub trait Builder: Send {
    fn login(&self, device: &Device) -> Result<String, String>;
    fn upload(&self, device: &Device) -> Result<String, String>;
    fn trigger(&self, device: &Device) -> Result<String, String>;
    fn query(&self, device: &Device) -> Result<String, String>;
    fn switch_bmc(&self, device: &Device) -> Result<String, String>;
}

/// 工厂方法
pub fn create_task(device: Device, builder: Box<dyn Builder>) -> Option<Box<dyn Task>> {
    match device.state {
        State::PendingLogin => Some(Box::new(LoginTask { device, builder })),
        State::PendingUpload => Some(Box::new(UploadTask { device, builder })),
        State::PendingTrigger => Some(Box::new(TriggerTask { device, builder })),
        State::Monitoring => Some(Box::new(MonitorTask { device, builder })),
        State::PendingSwitch => Some(Box::new(SwitchTask { device, builder })),
        _ => None,
    }
}