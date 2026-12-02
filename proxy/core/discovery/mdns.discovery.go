package discovery

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"sync"

	"github.com/hashicorp/mdns"
)

type MdnsAnnouncer struct {
	mu      sync.Mutex
	server  *mdns.Server
	running bool
}

// 为了适配 Announcer 接口，调整签名，内部处理error
func NewMdnsAnnouncer(ann *TunnelAnnounce) Announcer {
	a, err := newMdnsAnnouncerRaw(ann)
	if err != nil {
		fmt.Printf("[mdns announcer init err] %v\n", err)
		return nil
	}
	return a
}

// 内部raw构造
func newMdnsAnnouncerRaw(ann *TunnelAnnounce) (*MdnsAnnouncer, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var ips []net.IP
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 {
			continue
		}
		switch ifc.Name {
		case "awdl0", "llw0", "utun0", "utun1", "utun2", "utun3":
			continue
		}
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipnet.IP.To4()
			if ip == nil || !IsPrivateIPv4(ip) {
				continue
			}
			ips = append(ips, ip)
		}
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("no valid private ipv4 for mdns")
	}
	ip := ips[0]

	_, quicPortStr, err := net.SplitHostPort(ann.QUICAddr)
	if err != nil {
		return nil, fmt.Errorf("parse quic addr port failed: %w", err)
	}
	port, err := strconv.Atoi(quicPortStr)
	if err != nil {
		return nil, err
	}

	txt := []string{
		fmt.Sprintf("h2=%s", ann.HTTP2Addr),
		fmt.Sprintf("ssh=%s", ann.SSH2Addr),
		fmt.Sprintf("quic=%s", ann.QUICAddr),
		fmt.Sprintf("ver=%s", ann.Version),
	}

	// 前后都用 _proxy._tcp
	svc, err := mdns.NewMDNSService(
		"proxy-node",
		"_proxy._tcp",
		"local.",
		"",
		port,
		[]net.IP{ip},
		txt,
	)
	if err != nil {
		return nil, err
	}

	server, err := mdns.NewServer(&mdns.Config{Zone: svc})
	if err != nil {
		return nil, err
	}

	return &MdnsAnnouncer{
		server: server,
	}, nil
}

// Start：hashicorp/mdns NewServer 之后就自动广播，这里只做状态标记
func (m *MdnsAnnouncer) Start() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.running {
		return fmt.Errorf("mdns announcer already running")
	}
	m.running = true
	return nil
}

func (m *MdnsAnnouncer) Stop() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.running {
		return nil
	}
	m.running = false
	if m.server != nil {
		m.server.Shutdown()
	}
	return nil
}

// -------------------- MdnsFinder --------------------
type MdnsFinder struct {
	mu       sync.Mutex
	resultCh chan *TunnelAnnounce
	cancel   context.CancelFunc
	closed   bool
}

// 补齐工厂函数，适配 Finder 接口
func NewMdnsFinder() (Finder, error) {
	return &MdnsFinder{}, nil
}

func (f *MdnsFinder) Start(ctx context.Context) (<-chan *TunnelAnnounce, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return nil, fmt.Errorf("finder closed")
	}
	f.resultCh = make(chan *TunnelAnnounce, 8)
	lookupCtx, cancel := context.WithCancel(ctx)
	f.cancel = cancel

	entries := make(chan *mdns.ServiceEntry, 8)

	go func() {
		defer close(f.resultCh)
		defer cancel()
		for {
			select {
			case <-lookupCtx.Done():
				return
			case entry, ok := <-entries:
				if !ok || entry == nil {
					continue
				}
				var ann TunnelAnnounce
				for _, kv := range entry.InfoFields {
					parts := splitN(kv, "=", 2)
					if len(parts) != 2 {
						continue
					}
					switch parts[0] {
					case "h2":
						ann.HTTP2Addr = parts[1]
					case "ssh":
						ann.SSH2Addr = parts[1]
					case "quic":
						ann.QUICAddr = parts[1]
					case "ver":
						ann.Version = parts[1]
					}
				}
				// 避免空报文
				if ann.QUICAddr == "" && ann.HTTP2Addr == "" && ann.SSH2Addr == "" {
					continue
				}
				select {
				case f.resultCh <- &ann:
				case <-lookupCtx.Done():
					return
				}
			}
		}
	}()

	// 【和服务端对齐 _proxy._tcp】
	go func() {
		// mdns.Lookup 会阻塞，ctx控制退出
		mdns.Lookup("_proxy._tcp", entries)
	}()

	return f.resultCh, nil
}

func (f *MdnsFinder) Stop() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return nil
	}
	f.closed = true
	if f.cancel != nil {
		f.cancel()
		f.cancel = nil
	}
	return nil
}
