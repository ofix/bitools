use std::time::{Duration, Instant};
use bmc_upgrade_rs::{device, task, transport};

struct BenchTest;

impl task::Builder for BenchTest {
    async fn login(&self, d: &device::Device) -> anyhow::Result<device::Session> {
        let client = transport::Client::new(Duration::from_secs(3), true);
        let _ = client
            .do_request(transport::Request {
                method: "POST".into(),
                url: format!("{}/login", d.addr),
                headers: vec![],
                body: None,
            })
            .await?;
        Ok(device::Session {
            token: "mock".into(),
            cookie: String::new(),
        })
    }

    async fn upload(&self, d: &device::Device) -> anyhow::Result<()> {
        let client = transport::Client::new(Duration::from_secs(3), true);
        client
            .do_request(transport::Request {
                method: "POST".into(),
                url: format!("{}/upload", d.addr),
                headers: vec![("Authorization", &d.session.as_ref().unwrap().token)],
                body: None,
            })
            .await?;
        Ok(())
    }

    async fn trigger(&self, d: &device::Device) -> anyhow::Result<()> {
        let client = transport::Client::new(Duration::from_secs(3), true);
        client
            .do_request(transport::Request {
                method: "POST".into(),
                url: format!("{}/trigger", d.addr),
                headers: vec![("Authorization", &d.session.as_ref().unwrap().token)],
                body: None,
            })
            .await?;
        Ok(())
    }

    async fn query(&self, d: &device::Device) -> anyhow::Result<u8> {
        let client = transport::Client::new(Duration::from_secs(3), true);
        client
            .do_request(transport::Request {
                method: "GET".into(),
                url: format!("{}/progress", d.addr),
                headers: vec![("Authorization", &d.session.as_ref().unwrap().token)],
                body: None,
            })
            .await?;
        Ok((d.progress + 10).min(100))
    }

    async fn switch(&self, d: &device::Device) -> anyhow::Result<()> {
        let client = transport::Client::new(Duration::from_secs(3), true);
        client
            .do_request(transport::Request {
                method: "POST".into(),
                url: format!("{}/switch", d.addr),
                headers: vec![("Authorization", &d.session.as_ref().unwrap().token)],
                body: None,
            })
            .await?;
        Ok(())
    }
}

#[tokio::main]
async fn main() {
    const NUM_DEVICES: usize = 1000;
    const WORKERS: usize = 50;
    const TICK: Duration = Duration::from_millis(200);

    let mgr = device::Manager::new(WORKERS, TICK, BenchBMC);

    for i in 0..NUM_DEVICES {
        mgr.add_device(format!("bmc-{:03}", i), "http://127.0.0.1:8080");
    }

    let start = Instant::now();
    tokio::spawn(async move { mgr.run().await });

    loop {
        tokio::time::sleep(Duration::from_millis(500)).await;
        let snapshot = mgr.snapshot();
        let done = snapshot.iter().filter(|d| d.state == device::State::Done).count();
        let failed = snapshot
            .iter()
            .filter(|d| {
                d.state == device::State::Failed || d.state == device::State::Unreachable
            })
            .count();

        if done + failed >= NUM_DEVICES {
            println!(
                "Completed: {}, Failed: {}, Elapsed: {:?}",
                done,
                failed,
                start.elapsed()
            );
            break;
        }
    }
}