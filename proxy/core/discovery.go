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

// senderEntry 单网卡广播实例，绑定网卡IP对应的公告信息
type senderEntry struct {
	conn   *net.UDPConn
	bcast  *net.UDPAddr
	ifName string
	info   TunnelAnnounce // 当前网卡IP生成的公告
}

// Announcer 广播发送端
type Announcer struct {
	mu      sync.Mutex
	running bool
	senders []*senderEntry
}

// NewAnnouncerSimple 兼容旧调用风格，传入三个端口，自动填充网卡IP
// 示例：NewAnnouncerSimple("8080", "22", "8443")
func NewAnnouncerSimple(h2Port, sshPort, quicPort string) (*Announcer, error) {
	return NewAnnouncer(h2Port, sshPort, quicPort)
}

// NewAnnouncer 传入端口，自动遍历私网网卡，每个网卡生成对应公告
func NewAnnouncer(h2Port, sshPort, quicPort string) (*Announcer, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var senders []*senderEntry

	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		// 跳过苹果虚拟网卡、隧道网卡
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
			if err = setBroadcast(conn, true); err != nil {
				fmt.Printf("%s set broadcast failed: %v\n", ifc.Name, err)
				_ = conn.Close()
				continue
			}

			// ✅ 关键：用当前网卡IP拼接端口，不再写死0.0.0.0
			var h2Addr, sshAddr, quicAddr string
			if h2Port != "" {
				h2Addr = net.JoinHostPort(ip.String(), h2Port)
			}
			if sshPort != "" {
				sshAddr = net.JoinHostPort(ip.String(), sshPort)
			}
			if quicPort != "" {
				quicAddr = net.JoinHostPort(ip.String(), quicPort)
			}
			annInfo := TunnelAnnounce{
				HTTP2Addr: h2Addr,
				SSH2Addr:  sshAddr,
				QUICAddr:  quicAddr,
				Version:   "v1",
			}
			senders = append(senders, &senderEntry{
				conn:   conn,
				bcast:  bcastAddr,
				ifName: ifc.Name,
				info:   annInfo,
			})
			fmt.Printf("✅ 网卡 %s 已接入，IP=%s，广播地址：%s\n", ifc.Name, ip.String(), bcastAddr.String())
			break
		}
	}
	if len(senders) == 0 {
		return nil, fmt.Errorf("no valid private interface for broadcast")
	}
	return &Announcer{senders: senders}, nil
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
		a.mu.Lock()
		list := make([]*senderEntry, len(a.senders))
		copy(list, a.senders)
		a.mu.Unlock()

		for _, s := range list {
			payload, err := simplePack(s.info)
			if err != nil {
				fmt.Printf("pack %s info err: %v\n", s.ifName, err)
				continue
			}
			data := []byte(payload)
			_, err = s.conn.Write(data)
			if err != nil {
				fmt.Printf("send to %s(%s) err: %v\n", s.ifName, s.bcast, err)
			} else {
				rawJson, err := json.Marshal(s.info)
				if err != nil {
					fmt.Printf("marshal json err: %v\n", err)
					return
				}
				fmt.Printf("[DEBUG] 明文JSON: %s\n", rawJson)
				fmt.Printf("send data: %s\n", data)
			}
		}
	}

	sendOnce()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		a.mu.Lock()
		running := a.running
		a.mu.Unlock()
		if !running {
			break
		}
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
