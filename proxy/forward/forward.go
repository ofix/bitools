package forward

import (
	"context"
	"fmt"
	"net"
	"sync"

	"proxy/core"
)

// ProxyHandler 持有切换器，不再持有固定tunnel
type ProxyHandler struct {
	sw *core.TunnelSwitcher
	mu sync.Mutex
	// mux 缓存：key=隧道对象，一条隧道对应一个mux，隧道销毁后mux作废
	muxMap map[core.Tunnel]*core.StreamMux
}

var proxyCert *core.ProxyCertBundle

// SetHttpsProxyTLSCert 在启动 ServeProxy 之前调用，给 connect-tls 用
func SetHttpsProxyTLSCert(cert *core.ProxyCertBundle) {
	proxyCert = cert
}

func NewProxyHandler(sw *core.TunnelSwitcher) *ProxyHandler {
	return &ProxyHandler{
		sw:     sw,
		muxMap: make(map[core.Tunnel]*core.StreamMux),
	}
}

// GetProxyStream 每次请求流时实时取当前隧道
func (h *ProxyHandler) GetProxyStream(ctx context.Context) (net.Conn, error) {
	tun := h.sw.GetTunnel()
	if tun == nil {
		return nil, fmt.Errorf("no tunnel selected")
	}

	if tun.Multiplexable() {
		// QUIC / HTTP2 / SSH 原生多路复用，直接开流
		return tun.OpenStream(ctx)
	}

	// 非多路复用隧道，每个隧道单独一个 StreamMux
	h.mu.Lock()
	defer h.mu.Unlock()

	mux, ok := h.muxMap[tun]
	if !ok {
		mux = core.NewStreamMux(tun)
		if err := mux.BindTunnel(tun); err != nil {
			return nil, err
		}
		h.muxMap[tun] = mux
	}
	return mux.OpenMuxStream()
}

func ServeProxy(method string, sw *core.TunnelSwitcher) (int, error) {
	handler := NewProxyHandler(sw)
	switch method {
	case "socks5":
		return ServeSocks5(handler)
	case "connect":
		return ServeConnect(handler)
	case "connect-tls": // 新增：HTTPS代理 / CONNECT-over-TLS
		if proxyCert == nil {
			return 0, fmt.Errorf("connect-tls requires certificate, call SetHttpsProxyTLSCert first")
		}
		return ServeConnectTLS(handler, proxyCert)
	default:
		return 0, fmt.Errorf("unsupported proxy protocol %s", method)
	}
}
