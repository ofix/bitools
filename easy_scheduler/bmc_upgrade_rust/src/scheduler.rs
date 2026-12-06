//! 设备调度器：定期扫描到期设备，投递任务到异步池。

use std::collections::HashMap;
use std::sync::{Arc, RwLock};
use std::time::{Duration, Instant};

use crate::pool::TaskPool;
use crate::task::{build, Builder};

pub struct Scheduler<B: Builder> {
    devices: Arc<RwLock<HashMap<String, Device>>>,
    pool: Arc<TaskPool>,
    builder: Arc<B>,
    tick: Duration,
}

impl<B: Builder> Scheduler<B> {
    /// 创建调度器。
    pub fn new(workers: usize, tick: Duration, builder: B) -> Self {
        Self {
            devices: Arc::new(RwLock::new(HashMap::new())),
            pool: Arc::new(TaskPool::new(workers, Duration::from_secs(3))),
            builder: Arc::new(builder),
            tick,
        }
    }

    /// 注册设备。
    pub fn add_device(&self, id: impl Into<String>, addr: impl Into<String>) {
        let id = id.into();
        let addr = addr.into();
        self.devices.write().unwrap().insert(id.clone(), Device::new(id, addr));
    }

    /// 启动调度循环。
    pub async fn run(&self) {
        let mut interval = tokio::time::interval(self.tick);
        loop {
            interval.tick().await;
            self.dispatch();
        }
    }

    fn dispatch(&self) {
        let now = Instant::now();
        let mut devices = self.devices.write().unwrap();
        for (_, d) in devices.iter_mut() {
            if !d.can_run(now) {
                continue;
            }
            let task = build(d, &self.builder);
            if self.pool.submit(task) {
                d.begin_task(now);
            }
        }
    }

    /// 快照，供 UI 渲染。
    pub fn snapshot(&self) -> Vec<Device> {
        self.devices.read().unwrap().values().cloned().collect()
    }
}