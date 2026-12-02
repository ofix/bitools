package discovery

import (
	"context"
)

// Announcer 服务端公告器：向外广播本服务的隧道信息
type Announcer interface {
	Start() error
	Stop() error
}

// Finder 客户端探测器：监听并接收服务端公告报文
type Finder interface {
	// Start 启动探测，返回只读通道持续吐出收到的 TunnelAnnounce
	Start(ctx context.Context) (<-chan *TunnelAnnounce, error)
	Stop() error
}

// Mode 发现模式枚举，方便main里分支选择
type Mode string

const (
	ModeUDP  Mode = "udp" // 原 broadcast
	ModeMDNS Mode = "mdns"
)
