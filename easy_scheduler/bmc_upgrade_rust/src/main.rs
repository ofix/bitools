mod pool;
mod transport;
mod device;
mod task;

use std::time::Duration;
use crate::device::{Device, Session};
use crate::task::Builder;

struct BMC;

impl Builder for BMC {
    async fn login(&self, _d: &Device) -> anyhow::Result<Session> {
        Ok(Session { token: "xxx".into(), cookie: String::new() })
    }
    async fn upload(&self, _d: &Device) -> anyhow::Result<()> { Ok(()) }
    async fn trigger(&self, _d: &Device) -> anyhow::Result<()> { Ok(()) }
    async fn query(&self, d: &Device) -> anyhow::Result<u8> {
        Ok((d.progress + 10).min(100))
    }
    async fn switch(&self, _d: &Device) -> anyhow::Result<()> { Ok(()) }
}

#[tokio::main]
async fn main() -> anyhow::Result<()> {
    let mgr = device::Manager::new(50, Duration::from_millis(200), BMC);
    for i in 0..1000 {
        mgr.add_device(format!("bmc-{:03}", i), format!("https://10.0.0.{}", i + 1));
    }

    tokio::spawn(async move { mgr.run().await });

    loop {
        tokio::time::sleep(Duration::from_secs(1)).await;
        // 渲染进度
    }
}