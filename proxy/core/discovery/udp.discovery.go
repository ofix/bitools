package discovery

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"sync"
	"time"
)

// Marshal 编码：json -> base64
func (a *TunnelAnnounce) Marshal() ([]byte, error) {
	b, err := json.Marshal(a)
	if err != nil {
		return nil, err
	}
	dst := make([]byte, base64.StdEncoding.EncodedLen(len(b)))
	base64.StdEncoding.Encode(dst, b)
	return dst, nil
}

// Unmarshal 解码：base64 -> json
func (a *TunnelAnnounce) Unmarshal(data []byte) error {
	src := make([]byte, base64.StdEncoding.DecodedLen(len(data)))
	n, err := base64.StdEncoding.Decode(src, data)
	if err != nil {
		return err
	}
	return json.Unmarshal(src[:n], a)
}

// UDPAnnouncer 服务端广播公告器
type UDPAnnouncer struct {
	ann           *TunnelAnnounce
	period        time.Duration
	broadcastAddr string
	conn          *net.UDPConn
	stopCh        chan struct{}
	once          sync.Once
}

func NewUDPAnnouncer(ann *TunnelAnnounce, period time.Duration, broadcastAddr string) *UDPAnnouncer {
	return &UDPAnnouncer{
		ann:           ann,
		period:        period,
		broadcastAddr: broadcastAddr,
		stopCh:        make(chan struct{}),
	}
}

func (a *UDPAnnouncer) Start() error {
	addr, err := net.ResolveUDPAddr("udp4", a.broadcastAddr)
	if err != nil {
		return err
	}
	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return err
	}
	if err := setBroadcast(conn, true); err != nil {
		_ = conn.Close()
		return err
	}
	a.conn = conn

	go func() {
		ticker := time.NewTicker(a.period)
		defer ticker.Stop()

		payload, err := a.ann.Marshal()
		if err != nil {
			fmt.Printf("[announce] marshal failed: %v\n", err)
			return
		}

		for {
			select {
			case <-a.stopCh:
				return
			case <-ticker.C:
				_, err := conn.WriteToUDP(payload, addr)
				if err != nil {
					fmt.Printf("[announce] send err: %v\n", err)
				}
			}
		}
	}()
	return nil
}

func (a *UDPAnnouncer) Stop() error {
	var err error
	a.once.Do(func() {
		close(a.stopCh)
		if a.conn != nil {
			err = a.conn.Close()
		}
	})
	return err
}

// UDPFinder 客户端接收广播
type UDPFinder struct {
	mu       sync.Mutex
	conn     *net.UDPConn
	resultCh chan *TunnelAnnounce
	closed   bool
	cancel   context.CancelFunc
}

func NewUDPFinder() (Finder, error) {
	// 绑定 :10086 接收UDP广播
	udpAddr, err := net.ResolveUDPAddr("udp4", ":10086")
	if err != nil {
		return nil, err
	}
	conn, err := net.ListenUDP("udp4", udpAddr)
	if err != nil {
		return nil, err
	}

	f := &UDPFinder{
		conn:     conn,
		resultCh: make(chan *TunnelAnnounce, 8),
	}
	return f, nil
}

func (f *UDPFinder) Start(ctx context.Context) (<-chan *TunnelAnnounce, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return nil, net.ErrClosed
	}

	ctx, f.cancel = context.WithCancel(ctx)

	go func() {
		defer close(f.resultCh)
		buf := make([]byte, 2048)
		for {
			select {
			case <-ctx.Done():
				return
			default:
			}
			n, _, err := f.conn.ReadFromUDP(buf)
			if err != nil {
				return
			}

			var ann TunnelAnnounce
			if err := ann.Unmarshal(buf[:n]); err != nil {
				continue
			}
			select {
			case f.resultCh <- &ann:
			case <-ctx.Done():
				return
			}
		}
	}()

	return f.resultCh, nil
}

func (f *UDPFinder) Stop() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return nil
	}
	f.closed = true
	if f.cancel != nil {
		f.cancel()
	}
	if f.conn != nil {
		_ = f.conn.Close()
	}
	return nil
}
