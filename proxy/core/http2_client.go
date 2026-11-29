package core

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// HTTP2ClientTransport
// multiplexable=true: H2 CONNECT
// multiplexable=false: POST /tunnel 单管道
type HTTP2ClientTransport struct {
	mu            sync.Mutex
	remoteAddr    string
	client        *http.Client
	multiplexable bool
}

func NewHTTP2ClientTransport(remoteAddr string, multiplexable bool, tlsConfig *tls.Config) (Transport, error) {
	tr := &http.Transport{
		TLSClientConfig:   tlsConfig,
		ForceAttemptHTTP2: true,
	}
	cli := &HTTP2ClientTransport{
		remoteAddr:    remoteAddr,
		multiplexable: multiplexable,
		client: &http.Client{
			Transport: tr,
		},
	}
	return cli, nil
}

func (c *HTTP2ClientTransport) Multiplexable() bool {
	return c.multiplexable
}

// ✅ 改成 io.ReadWriteCloser，对齐 Transport 接口
func (c *HTTP2ClientTransport) OpenStream(ctx context.Context) (net.Conn, error) {
	if c.multiplexable {
		return c.openConnect(ctx)
	}
	return c.openPostTunnel(ctx)
}

func (c *HTTP2ClientTransport) AcceptStream(ctx context.Context) (net.Conn, error) {
	return nil, errors.New("client side: use OpenStream")
}

func (c *HTTP2ClientTransport) Close() error {
	c.client.CloseIdleConnections()
	return nil
}

// openConnect H2 CONNECT
// 注意：标准 http.Transport 这里是有缺陷的，后面需要替换 x/net/http2 方案
func (c *HTTP2ClientTransport) openConnect(ctx context.Context) (net.Conn, error) {
	req := &http.Request{
		Method: http.MethodConnect,
		URL: &url.URL{
			Scheme: "https",
			Host:   c.remoteAddr,
		},
		Host: c.remoteAddr,
	}
	req = req.WithContext(ctx)
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("connect failed status=%d", resp.StatusCode)
	}
	hj, ok := resp.Body.(io.ReadWriteCloser)
	if !ok {
		_ = resp.Body.Close()
		return nil, errors.New("response body not hijackable: std http.Transport does not support h2 connect hijack")
	}
	return &h2ConnectConn{rw: hj}, nil
}

func (c *HTTP2ClientTransport) openPostTunnel(ctx context.Context) (net.Conn, error) {
	pr, pw := io.Pipe()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+c.remoteAddr+"/tunnel", pr)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := c.client.Do(req)
	if err != nil {
		_ = pw.Close()
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		_ = pw.Close()
		_ = resp.Body.Close()
		return nil, fmt.Errorf("post tunnel status=%d", resp.StatusCode)
	}
	tunnel := &postTunnelConn{
		pr: pr,
		pw: pw,
		rc: resp.Body,
	}
	return tunnel, nil
}

// openPostTunnel POST /tunnel 单管道，给 mux 使用

// h2ConnectConn 包装 CONNECT hijack 流
type h2ConnectConn struct {
	rw io.ReadWriteCloser
}

func (h *h2ConnectConn) Read(p []byte) (int, error)         { return h.rw.Read(p) }
func (h *h2ConnectConn) Write(p []byte) (int, error)        { return h.rw.Write(p) }
func (h *h2ConnectConn) Close() error                       { return h.rw.Close() }
func (h *h2ConnectConn) LocalAddr() net.Addr                { return nil }
func (h *h2ConnectConn) RemoteAddr() net.Addr               { return nil }
func (h *h2ConnectConn) SetDeadline(t time.Time) error      { return nil }
func (h *h2ConnectConn) SetReadDeadline(t time.Time) error  { return nil }
func (h *h2ConnectConn) SetWriteDeadline(t time.Time) error { return nil }

// postTunnelConn POST 双向管道包装
type postTunnelConn struct {
	pr *io.PipeReader
	pw *io.PipeWriter
	rc io.ReadCloser
}

func (t *postTunnelConn) Read(p []byte) (int, error) {
	return t.rc.Read(p)
}

func (t *postTunnelConn) Write(p []byte) (int, error) {
	return t.pw.Write(p)
}

func (t *postTunnelConn) Close() error {
	_ = t.pw.Close()
	_ = t.pr.Close()
	_ = t.rc.Close()
	return nil
}

func (t *postTunnelConn) LocalAddr() net.Addr                { return nil }
func (t *postTunnelConn) RemoteAddr() net.Addr               { return nil }
func (t *postTunnelConn) SetDeadline(_ time.Time) error      { return nil }
func (t *postTunnelConn) SetReadDeadline(_ time.Time) error  { return nil }
func (t *postTunnelConn) SetWriteDeadline(_ time.Time) error { return nil }
