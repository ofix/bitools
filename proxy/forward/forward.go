package forward

import (
	"context"
	"fmt"
	"net"
	"sync"

	"proxy/core"
)

// ProxyHandler 持有 transport 和可选的 mux，避免每连接重建
type ProxyHandler struct {
	tr  core.Transport
	mu  sync.Mutex
	mux *core.StreamMux // 非多路复用 transport 时惰性创建
}

func NewProxyHandler(tr core.Transport) *ProxyHandler {
	return &ProxyHandler{tr: tr}
}

func (h *ProxyHandler) GetProxyStream(ctx context.Context) (net.Conn, error) {
	if h.tr.Multiplexable() {
		// 原生多路复用（QUIC/SSH/H2），直接开流
		return h.tr.OpenStream(ctx)
	}

	// 非多路复用：惰性创建 mux，全局只创建一次
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.mux == nil {
		h.mux = core.NewStreamMux(h.tr)
		if err := h.mux.BindTransport(h.tr); err != nil {
			return nil, err
		}
	}
	return h.mux.OpenMuxStream()
}

func ServeProxy(proto string, tr core.Transport) (int, error) {
	handler := NewProxyHandler(tr)
	switch proto {
	case "socks5":
		return ServeSocks5(handler)
	case "connect":
		return ServeConnect(handler)
	default:
		return 0, fmt.Errorf("unsupported proto %s", proto)
	}
}
