package discovery

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"
)

// Marshal 编码：json -> 移位xor加密 -> base64
func (a *TunnelAnnounce) Marshal() ([]byte, error) {
	b, err := json.Marshal(a)
	if err != nil {
		return nil, err
	}
	enc := encodePayload(b)
	dst := make([]byte, base64.StdEncoding.EncodedLen(len(enc)))
	base64.StdEncoding.Encode(dst, enc)
	return dst, nil
}

// Unmarshal 解码：base64 -> 移位xor解密 -> json
func (a *TunnelAnnounce) Unmarshal(data []byte) error {
	src := make([]byte, base64.StdEncoding.DecodedLen(len(data)))
	n, err := base64.StdEncoding.Decode(src, data)
	if err != nil {
		return err
	}
	dec := decodePayload(src[:n])
	return json.Unmarshal(dec, a)
}

// singleSender 单网卡发送实例：新增 ifIP，保存本网卡IP
type singleSender struct {
	conn   *net.UDPConn
	bcast  *net.UDPAddr
	ifIP   net.IP
	ifName string
	port   string
	ver    string
}

// UDPAnnouncer 服务端广播公告器
type UDPAnnouncer struct {
	baseH2       string
	baseSSH      string
	baseQUICPort string
	version      string
	certServer   string

	period  time.Duration
	senders []*singleSender
	stopCh  chan struct{}
	once    sync.Once
	mu      sync.Mutex
	running bool
}

// NewUDPAnnouncer 改造：不再传入完整ann，传入端口和版本
// 第三个参数 broadcastAddr 保留占位兼容旧签名，不再使用
func NewUDPAnnouncer(ann *TunnelAnnounce, period time.Duration) *UDPAnnouncer {
	return &UDPAnnouncer{
		baseH2:       ann.HTTP2Addr,
		baseSSH:      ann.SSH2Addr,
		baseQUICPort: extractPort(ann.QUICAddr),
		certServer:   ann.CertServerAddr,
		version:      ann.Version,
		period:       period,
		stopCh:       make(chan struct{}),
	}
}
func extractPort(addr string) string {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return ""
	}
	return port
}

// Start 启动多网卡广播，每张网卡独立socket向外发本子网广播包，公告自带本机网卡IP
func (a *UDPAnnouncer) Start() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.running {
		return errors.New("UDPAnnouncer already running")
	}

	ifaces, err := net.Interfaces()
	if err != nil {
		return err
	}
	var senders []*singleSender

	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		switch ifc.Name {
		case "awdl0", "llw0", "utun0", "utun1", "utun2", "utun3", "virbr0":
			continue
		}
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipnet, ok := addr.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipnet.IP.To4()
			if ip == nil || !IsPrivateIPv4(ip) {
				continue
			}
			bcastIP := CalcBroadcast(ipnet)
			bcastUDP := &net.UDPAddr{IP: bcastIP, Port: 10086}
			srcUDP := &net.UDPAddr{IP: ip, Port: 0}

			conn, err := net.DialUDP("udp4", srcUDP, bcastUDP)
			if err != nil {
				fmt.Printf("[announce] skip iface %s, dial udp err: %v\n", ifc.Name, err)
				continue
			}
			// util.go setBroadcast
			if err := setBroadcast(conn, true); err != nil {
				_ = conn.Close()
				fmt.Printf("[announce] %s set SO_BROADCAST failed: %v\n", ifc.Name, err)
				continue
			}
			senders = append(senders, &singleSender{
				conn:   conn,
				bcast:  bcastUDP,
				ifIP:   ip,
				ifName: ifc.Name,
				port:   a.baseQUICPort,
				ver:    a.version,
			})
			fmt.Printf("✅ 网卡 %s 接入广播, IP=%s, bcast=%s\n", ifc.Name, ip.String(), bcastUDP.String())
			break
		}
	}
	if len(senders) == 0 {
		return errors.New("no valid private ethernet interface found for broadcast")
	}
	a.senders = senders
	a.running = true

	go a.loop()
	return nil
}

func (a *UDPAnnouncer) loop() {
	ticker := time.NewTicker(a.period)
	defer ticker.Stop()

	for {
		select {
		case <-a.stopCh:
			return
		case <-ticker.C:
			a.mu.Lock()
			senderList := make([]*singleSender, len(a.senders))
			copy(senderList, a.senders)
			a.mu.Unlock()

			for _, s := range senderList {
				ann := TunnelAnnounce{
					HTTP2Addr:      a.baseH2,
					SSH2Addr:       a.baseSSH,
					QUICAddr:       net.JoinHostPort(s.ifIP.String(), s.port),
					CertServerAddr: a.certServer,
					Version:        s.ver,
				}
				payload, err := ann.Marshal()
				if err != nil {
					fmt.Printf("[announce] marshal tunnel announce err: %v\n", err)
					continue
				}
				_, err = s.conn.Write(payload)
				if err != nil {
					fmt.Printf("[announce] send %s -> %s err: %v\n", s.ifName, s.bcast, err)
				}
			}
		}
	}
}

// Stop 停止，关闭所有网卡socket
func (a *UDPAnnouncer) Stop() error {
	var retErr error
	a.once.Do(func() {
		close(a.stopCh)
		a.mu.Lock()
		defer a.mu.Unlock()
		a.running = false
		for _, s := range a.senders {
			if err := s.conn.Close(); err != nil {
				retErr = err
			}
		}
		a.senders = nil
	})
	return retErr
}

// UDPFinder 客户端接收广播，增加去重 + Read超时，防止goroutine卡死
type UDPFinder struct {
	mu        sync.Mutex
	conn      *net.UDPConn
	resultCh  chan *TunnelAnnounce
	closed    bool
	cancel    context.CancelFunc
	seenCache map[string]time.Time
}

func NewUDPFinder() (Finder, error) {
	udpAddr, err := net.ResolveUDPAddr("udp4", ":10086")
	if err != nil {
		return nil, err
	}
	conn, err := net.ListenUDP("udp4", udpAddr)
	if err != nil {
		return nil, err
	}

	f := &UDPFinder{
		conn:      conn,
		resultCh:  make(chan *TunnelAnnounce, 8),
		seenCache: make(map[string]time.Time),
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
		defer func() {
			_ = f.conn.Close()
		}()
		buf := make([]byte, 2048)
		for {
			select {
			case <-ctx.Done():
				return
			default:
			}
			_ = f.conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
			n, _, err := f.conn.ReadFromUDP(buf)
			if err != nil {
				var ne net.Error
				if errors.As(err, &ne) && ne.Timeout() {
					continue
				}
				return
			}

			var ann TunnelAnnounce
			rawPkt := string(buf[:n])
			if err := ann.Unmarshal(buf[:n]); err != nil {
				continue
			}

			f.mu.Lock()
			now := time.Now()
			last, exists := f.seenCache[rawPkt]
			if exists && now.Sub(last) < dupFilterWindow {
				f.mu.Unlock()
				continue
			}
			f.seenCache[rawPkt] = now
			for k, t := range f.seenCache {
				if now.Sub(t) > dupFilterWindow*2 {
					delete(f.seenCache, k)
				}
			}
			f.mu.Unlock()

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
