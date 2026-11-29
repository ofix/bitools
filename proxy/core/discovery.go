package core

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"sync"
	"time"

	"golang.org/x/net/ipv4"
)

const (
	multicastAddr   = "239.255.0.1:10086"
	xorKey          = "proxyserver007"
	shiftBits       = 3
	dupFilterWindow = 1500 * time.Millisecond // 去重窗口
)

// TunnelAnnounce 公告报文
type TunnelAnnounce struct {
	HTTP2Addr string `json:"h2"`
	SSH2Addr  string `json:"ssh"`
	QUICAddr  string `json:"quic"`
	Version   string `json:"ver"`
}

// IsPrivateIPv4 RFC1918 私网判断：10/8,172.16-31/12,192.168/16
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

// rotL 单字节循环左移
func rotL(b byte, n int) byte {
	n = n & 7
	return (b << n) | (b >> (8 - n))
}

// rotR 单字节循环右移
func rotR(b byte, n int) byte {
	n = n & 7
	return (b >> n) | (b << (8 - n))
}

// encodePayload 加密：原始 -> rotL -> 逐字节异或
func encodePayload(raw []byte) []byte {
	out := make([]byte, len(raw))
	for i := 0; i < len(raw); i++ {
		v := rotL(raw[i], shiftBits)
		v ^= xorKey[i%len(xorKey)]
		out[i] = v
	}
	return out
}

// decodePayload 解密：异或还原 -> rotR
func decodePayload(scr []byte) []byte {
	out := make([]byte, len(scr))
	for i := 0; i < len(scr); i++ {
		v := scr[i] ^ xorKey[i%len(xorKey)]
		v = rotR(v, shiftBits)
		out[i] = v
	}
	return out
}

// simplePack 打包：json -> 混淆 -> base64
func simplePack(v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	scrambled := encodePayload(raw)
	return base64.StdEncoding.EncodeToString(scrambled), nil
}

// simpleUnpack 解包：base64 -> 混淆还原 -> json
func simpleUnpack(b64Str string, out any) error {
	scrambled, err := base64.StdEncoding.DecodeString(b64Str)
	if err != nil {
		return err
	}
	plain := decodePayload(scrambled)
	return json.Unmarshal(plain, out)
}

// Announcer 公告广播器：多网卡私网全部发组播
type Announcer struct {
	mu      sync.Mutex
	info    TunnelAnnounce
	running bool
	conns   []*net.UDPConn
}

// NewAnnouncer 构造，自动遍历所有合法私网网卡，每个网卡独立UDP连接
func NewAnnouncer(info TunnelAnnounce) (*Announcer, error) {
	mcastDst, err := net.ResolveUDPAddr("udp", multicastAddr)
	if err != nil {
		return nil, err
	}

	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}

	var conns []*net.UDPConn
	for _, ifc := range ifaces {
		// 跳过 down、回环
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		// 跳过苹果私有、VPN隧道类网卡
		switch ifc.Name {
		case "awdl0", "llw0", "utun0", "utun1", "utun2", "utun3":
			continue
		}

		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipNet.IP.To4()
			if ip == nil {
				continue
			}
			// 只放行RFC1918私网，跳过169.254链路本地
			if !IsPrivateIPv4(ip) {
				continue
			}
			if ip[0] == 169 && ip[1] == 254 {
				continue
			}

			srcBind := &net.UDPAddr{IP: ip, Port: 0}
			conn, err := net.DialUDP("udp", srcBind, mcastDst)
			if err != nil {
				continue
			}
			conns = append(conns, conn)
		}
	}

	if len(conns) == 0 {
		return nil, fmt.Errorf("no valid private lan interface for multicast announce")
	}

	return &Announcer{
		info:  info,
		conns: conns,
	}, nil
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
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for a.running {
		<-ticker.C
		payload, err := simplePack(a.info)
		if err != nil {
			continue
		}
		data := []byte(payload)

		a.mu.Lock()
		for _, c := range a.conns {
			_, _ = c.Write(data)
		}
		a.mu.Unlock()
	}
}

func (a *Announcer) Stop() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.running = false
	for _, c := range a.conns {
		_ = c.Close()
	}
	a.conns = nil
}

// Finder 发现端，带重复包过滤
type Finder struct {
	conn    *ipv4.PacketConn
	mu      sync.Mutex
	lastB64 string
	lastTs  time.Time
}

// NewFinder 自动遍历网卡，只在私网网卡加入组播组
func NewFinder() (*Finder, error) {
	addr, err := net.ResolveUDPAddr("udp", multicastAddr)
	if err != nil {
		return nil, err
	}

	udpConn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4zero, Port: addr.Port})
	if err != nil {
		return nil, err
	}
	if err := udpConn.SetReadBuffer(2048); err != nil {
		_ = udpConn.Close()
		return nil, err
	}

	packetConn := ipv4.NewPacketConn(udpConn)
	// 局域网TTL=1，开启回环方便本机调试
	_ = packetConn.SetMulticastTTL(1)
	_ = packetConn.SetMulticastLoopback(true)

	ifaces, err := net.Interfaces()
	if err != nil {
		_ = udpConn.Close()
		return nil, err
	}
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		switch ifc.Name {
		case "awdl0", "llw0", "utun0", "utun1", "utun2", "utun3":
			continue
		}
		// 检查该网卡是否拥有私网IP，再加入组播
		hasPrivate := false
		addrs, err := ifc.Addrs()
		if err == nil {
			for _, a := range addrs {
				ipNet, ok := a.(*net.IPNet)
				if !ok {
					continue
				}
				if IsPrivateIPv4(ipNet.IP) {
					hasPrivate = true
					break
				}
			}
		}
		if !hasPrivate {
			continue
		}
		_ = packetConn.JoinGroup(&ifc, addr)
	}

	return &Finder{conn: packetConn}, nil
}

// WaitAnnounce 阻塞等待一条合法公告，自动过滤重复包
func (f *Finder) WaitAnnounce() (*TunnelAnnounce, error) {
	buf := make([]byte, 1024)
	for {
		n, _, _, err := f.conn.ReadFrom(buf)
		if err != nil {
			return nil, err
		}
		b64Str := string(buf[:n])

		f.mu.Lock()
		now := time.Now()
		dup := b64Str == f.lastB64 && now.Sub(f.lastTs) < dupFilterWindow
		if !dup {
			f.lastB64 = b64Str
			f.lastTs = now
		}
		f.mu.Unlock()
		if dup {
			continue
		}

		var ann TunnelAnnounce
		err = simpleUnpack(b64Str, &ann)
		if err != nil {
			continue
		}
		return &ann, nil
	}
}

func (f *Finder) Close() {
	if f.conn != nil {
		_ = f.conn.Close()
	}
}
