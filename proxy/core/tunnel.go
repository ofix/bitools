// package core

// import (
// 	"context"
// 	"net"
// )

// // Tunnel
// // Multiplexable=true  -> SSH / QUIC / H2 CONNECT 原生多路，直接返回net.Conn，不走mux
// // Multiplexable=false -> HTTP2 POST /tunnel 单管道，交给 mux.go 的 StreamMux
// type Tunnel interface {
// 	Multiplexable() bool
// 	OpenStream(ctx context.Context) (net.Conn, error)
// 	AcceptStream(ctx context.Context) (net.Conn, error)
// 	Close() error
// }

package core

import (
	"context"
	"net"
)

// Tunnel 你原有定义
type Tunnel interface {
	Multiplexable() bool
	OpenStream(ctx context.Context) (net.Conn, error)
	AcceptStream(ctx context.Context) (net.Conn, error)
	Close() error
}
