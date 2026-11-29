package forward

import (
	"context"
	"fmt"
	"net"

	"proxy/core"
)

// ServeProxy 启动本地 socks5 / connect 代理
// 内部自动判断 transport 是否原生多路，决定是否包装 StreamMux
func ServeProxy(proto string, tr core.Transport) (int, error) {
	switch proto {
	case "socks5":
		return ServeSocks5(tr)
	case "connect":
		return ServeConnect(tr)
	default:
		return 0, fmt.Errorf("unsupported proto %s", proto)
	}
}

// GetProxyStream 【核心分支】
func GetProxyStream(ctx context.Context, tr core.Transport) (net.Conn, error) {
	if tr.Multiplexable() {
		// 原生多路：SSH2 / QUIC / H2 CONNECT，直接开流，不走mux
		return tr.OpenStream(ctx)
	}
	// POST Tunnel 单管道：必须套 StreamMux
	mux := core.NewStreamMux(tr)
	if err := mux.BindTransport(tr); err != nil {
		return nil, err
	}
	return mux.OpenMuxStream()
}
