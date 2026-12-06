package bmc_upgrade_go

// Package transport 提供与业务无关的 HTTPS 请求抽象。
// 上层只需实现 Request，即可复用统一的超时、TLS、重试策略。

import (
	"context"
	"crypto/tls"
	"io"
	"net/http"
	"time"
)

// Request 描述一次 HTTPS 调用所需的全部信息。
// 使用方式：构造 Request 后交给 Client.Do，无需关心底层连接细节。
type Request struct {
	Method  string            // HTTP 方法，如 "GET" / "POST"
	URL     string            // 完整 URL，含 scheme
	Headers map[string]string // 请求头，可放 session token
	Body    io.Reader         // 请求体，GET 可为 nil
	Timeout time.Duration     // 单次请求超时，<=0 时使用 Client 默认值
}

// Client 是线程安全的 HTTPS 客户端，内部复用连接池。
type Client struct {
	httpClient *http.Client
	defaultTO  time.Duration
}

// NewClient 创建一个带 TLS 配置的 HTTPS 客户端。
// insecureSkipVerify 仅用于 BMC 自签证书场景，生产环境应传入证书校验。
func NewClient(defaultTimeout time.Duration, insecureSkipVerify bool) *Client {
	return &Client{
		httpClient: &http.Client{
			Transport: &http.Transport{
				TLSClientConfig:     &tls.Config{InsecureSkipVerify: insecureSkipVerify},
				MaxIdleConns:        100,
				MaxIdleConnsPerHost: 10,
				IdleConnTimeout:     90 * time.Second,
			},
		},
		defaultTO: defaultTimeout,
	}
}

// Do 执行一次 HTTPS 请求，返回响应体字节。
// ctx 控制整体取消；Request.Timeout 控制单次超时。
func (c *Client) Do(ctx context.Context, req Request) ([]byte, error) {
	to := req.Timeout
	if to <= 0 {
		to = c.defaultTO
	}
	ctx, cancel := context.WithTimeout(ctx, to)
	defer cancel()

	r, err := http.NewRequestWithContext(ctx, req.Method, req.URL, req.Body)
	if err != nil {
		return nil, err
	}
	for k, v := range req.Headers {
		r.Header.Set(k, v)
	}

	resp, err := c.httpClient.Do(r)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return nil, &HTTPError{StatusCode: resp.StatusCode, URL: req.URL}
	}
	return io.ReadAll(resp.Body)
}

// HTTPError 表示非 2xx 响应。
type HTTPError struct {
	StatusCode int
	URL        string
}

func (e *HTTPError) Error() string {
	return "http error: " + e.URL + " status=" + http.StatusText(e.StatusCode)
}
