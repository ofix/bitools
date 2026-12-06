//! 通用 HTTPS 请求抽象，与业务无关。
//! 上层只需构造 `HttpRequest`，交给 `HttpClient::do_request` 即可。

use std::collections::HashMap;
use std::time::Duration;

/// 一次 HTTPS 请求的描述。
#[derive(Debug, Clone)]
pub struct HttpRequest {
    pub method: String,
    pub url: String,
    pub headers: HashMap<String, String>,
    pub body: Option<Vec<u8>>,
    pub timeout: Option<Duration>,
}

impl HttpRequest {
    /// 快捷构造 GET 请求。
    pub fn get(url: impl Into<String>) -> Self {
        Self {
            method: "GET".into(),
            url: url.into(),
            headers: HashMap::new(),
            body: None,
            timeout: None,
        }
    }
}

/// 线程安全的 HTTPS 客户端，内部复用连接池。
pub struct HttpClient {
    inner: reqwest::Client,
    default_timeout: Duration,
}

impl HttpClient {
    /// 创建客户端。`insecure` 仅用于 BMC 自签证书场景。
    pub fn new(default_timeout: Duration, insecure: bool) -> anyhow::Result<Self> {
        let inner = reqwest::Client::builder()
            .danger_accept_invalid_certs(insecure)
            .pool_max_idle_per_host(10)
            .build()?;
        Ok(Self { inner, default_timeout })
    }

    /// 执行一次请求，返回响应体字节。
    pub async fn do_request(&self, req: HttpRequest) -> anyhow::Result<Vec<u8>> {
        let timeout = req.timeout.unwrap_or(self.default_timeout);
        let mut builder = match req.method.as_str() {
            "GET" => self.inner.get(&req.url),
            "POST" => self.inner.post(&req.url),
            "PUT" => self.inner.put(&req.url),
            "DELETE" => self.inner.delete(&req.url),
            _ => return Err(anyhow::anyhow!("unsupported method")),
        };
        for (k, v) in &req.headers {
            builder = builder.header(k, v);
        }
        if let Some(body) = req.body {
            builder = builder.body(body);
        }
        let resp = builder.timeout(timeout).send().await?;
        let status = resp.status();
        if !status.is_success() {
            return Err(anyhow::anyhow!("http error: {} {}", req.url, status));
        }
        Ok(resp.bytes().await?.to_vec())
    }
}