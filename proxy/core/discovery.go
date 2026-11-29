package core

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"sync"
	"time"
)

const (
	port            = 10086
	xorKey          = "proxyserver007"
	shiftBits       = 3
	dupFilterWindow = 1500 * time.Millisecond
)

// TunnelAnnounce 广播报文结构体
type TunnelAnnounce struct {
	HTTP2Addr string `json:"h2"`
	SSH2Addr  string `json:"ssh"`
	QUICAddr  string `json:"quic"`
	Version   string `json:"ver"`
}

// NewAnnouncerSimple 兼容旧调用风格
func NewAnnouncerSimple(h2, ssh, quic string) (*Announcer, error) {
	return NewAnnouncer(TunnelAnnounce{
		HTTP2Addr: h2,
		SSH2Addr:  ssh,
		QUICAddr:  quic,
		Version:   "v1",
	})
}

// IsPrivateIPv4 RFC1918私网地址判断
func IsPrivateIPv4(ip net.IP) bool {
	ip = ip.To4()
	if ip == nil {
		return false
	}
	if ip[0] == 10 {
		return true
	}
	if ip[0] == 172 && ip[1] >= 16 && ip[1] <= 31 {
		return true
	}
	if ip[0] == 192 && ip[1] == 168 {
		return true
	}
	return false
}

// CalcBroadcast 计算子网广播地址
func CalcBroadcast(n *net.IPNet) net.IP {
	ip := n.IP.To4()
	mask := n.Mask
	bcast := make(net.IP, 4)
	for i := 0; i < 4; i++ {
		bcast[i] = ip[i] | ^mask[i]
	}
	return bcast
}

func rotL(b byte, n int) byte {
	n &= 7
	return (b << n) | (b >> (8 - n))
}
func rotR(b byte, n int) byte {
	n &= 7
	return (b >> n) | (b << (8 - n))
}

func encodePayload(raw []byte) []byte {
	out := make([]byte, len(raw))
	for i := 0; i < len(raw); i++ {
		v := rotL(raw[i], shiftBits)
		v ^= xorKey[i%len(xorKey)]
		out[i] = v
	}
	return out
}
func decodePayload(scr []byte) []byte {
	out := make([]byte, len(scr))
	for i := 0; i < len(scr); i++ {
		v := scr[i] ^ xorKey[i%len(xorKey)]
		v = rotR(v, shiftBits)
		out[i] = v
	}
	return out
}

func simplePack(v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(encodePayload(raw)), nil
}
func simpleUnpack(b64Str string, out any) error {
	raw, err := base64.StdEncoding.DecodeString(b64Str)
	if err != nil {
		return err
	}
	return json.Unmarshal(decodePayload(raw), out)
}

// Announcer 广播发送端
type Announcer struct {
	mu      sync.Mutex
	info    TunnelAnnounce
	running bool
	senders []struct {
		conn   *net.UDPConn
		bcast  *net.UDPAddr
		ifName string
	}
}

func NewAnnouncer(info TunnelAnnounce) (*Announcer, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var senders []struct {
		conn   *net.UDPConn
		bcast  *net.UDPAddr
		ifName string
	}

	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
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
			bcastIP := CalcBroadcast(ipnet)
			bcastAddr := &net.UDPAddr{IP: bcastIP, Port: port}
			srcAddr := &net.UDPAddr{IP: ip, Port: 0}
			conn, err := net.DialUDP("udp4", srcAddr, bcastAddr)
			if err != nil {
				fmt.Printf("skip %s, dial err: %v\n", ifc.Name, err)
				continue
			}
			// 替换原来不存在的 SetBroadcast
			if err = setBroadcast(conn, true); err != nil {
				fmt.Printf("%s set broadcast failed: %v\n", ifc.Name, err)
				_ = conn.Close()
				continue
			}
			senders = append(senders, struct {
				conn   *net.UDPConn
				bcast  *net.UDPAddr
				ifName string
			}{conn: conn, bcast: bcastAddr, ifName: ifc.Name})
			fmt.Printf("✅ 网卡 %s 已接入，广播地址：%s\n", ifc.Name, bcastAddr.String())
			break
		}
	}
	if len(senders) == 0 {
		return nil, fmt.Errorf("no valid private interface for broadcast")
	}
	return &Announcer{info: info, senders: senders}, nil
}

func (a *Announcer) Start() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.running {
		return fmt.Errorf("announcer already running")
	}
	a.running = true
	go a.loop()
	return nil
}

func (a *Announcer) loop() {
	sendOnce := func() {
		payload, err := simplePack(a.info)
		if err != nil {
			return
		}
		data := []byte(payload)
		a.mu.Lock()
		defer a.mu.Unlock()
		for _, s := range a.senders {
			_, err := s.conn.Write(data)
			if err != nil {
				fmt.Printf("send to %s(%s) err: %v\n", s.ifName, s.bcast, err)
			}
		}
	}
	sendOnce()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for a.running {
		<-ticker.C
		sendOnce()
	}
}

func (a *Announcer) Stop() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.running = false
	for _, s := range a.senders {
		_ = s.conn.Close()
	}
	a.senders = nil
}

// Finder 接收端
type Finder struct {
	mu        sync.Mutex
	conn      *net.UDPConn
	lastPkt   map[string]time.Time
	onReceive func(TunnelAnnounce)
	waitCh    chan TunnelAnnounce
	errCh     chan error
}

func NewFinder(onReceive func(TunnelAnnounce)) (*Finder, error) {
	udpAddr := &net.UDPAddr{IP: net.IPv4zero, Port: port}
	conn, err := net.ListenUDP("udp4", udpAddr)
	if err != nil {
		return nil, err
	}
	f := &Finder{
		conn:      conn,
		lastPkt:   make(map[string]time.Time),
		onReceive: onReceive,
		waitCh:    make(chan TunnelAnnounce, 1),
		errCh:     make(chan error, 1),
	}
	go f.recvLoop()
	return f, nil
}

// WaitAnnounce 返回指针，兼容需要 *TunnelAnnounce 的调用
func (f *Finder) WaitAnnounce() (*TunnelAnnounce, error) {
	select {
	case pkt := <-f.waitCh:
		return &pkt, nil
	case err := <-f.errCh:
		return nil, err
	}
}

func (f *Finder) recvLoop() {
	buf := make([]byte, 2048)
	for {
		n, _, err := f.conn.ReadFromUDP(buf)
		if err != nil {
			select {
			case f.errCh <- err:
			default:
			}
			close(f.waitCh)
			return
		}
		b64Str := string(buf[:n])
		var pkt TunnelAnnounce
		if err := simpleUnpack(b64Str, &pkt); err != nil {
			continue
		}
		key := b64Str
		f.mu.Lock()
		now := time.Now()
		last, ok := f.lastPkt[key]
		if ok && now.Sub(last) < dupFilterWindow {
			f.mu.Unlock()
			continue
		}
		f.lastPkt[key] = now
		for k, t := range f.lastPkt {
			if now.Sub(t) > dupFilterWindow*2 {
				delete(f.lastPkt, k)
			}
		}
		f.mu.Unlock()

		select {
		case f.waitCh <- pkt:
		default:
		}
		if f.onReceive != nil {
			f.onReceive(pkt)
		}
	}
}

func (f *Finder) Close() {
	_ = f.conn.Close()
}
