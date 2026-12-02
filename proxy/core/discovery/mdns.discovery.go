package discovery

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

var mdnsMulticast = &net.UDPAddr{
	IP:   net.ParseIP("224.0.0.251"),
	Port: 5353,
}

// ==================== Announcer 宣告器 ====================
type MdnsAnnouncer struct {
	mu       sync.Mutex
	running  bool
	stopChan chan struct{}
	pkt      []byte
	goodbye  []byte
	bindIP   net.IP
}

// NewMdnsAnnouncer 【你原来的构造函数，原样保留】
func NewMdnsAnnouncer(ann *TunnelAnnounce) *MdnsAnnouncer {
	ip, err := getLocalIPv4()
	if err != nil {
		panic(err) // 或者内部存err，看你项目习惯；UDPAnnouncer这里没有error返回，所以保持一致
	}
	portStr := extractPort(ann.QUICAddr)
	port, _ := strconv.Atoi(portStr)

	txtRecords := []string{
		fmt.Sprintf("h2=%s", ann.HTTP2Addr),
		fmt.Sprintf("ssh=%s", ann.SSH2Addr),
		fmt.Sprintf("quic=%s", ann.QUICAddr),
		fmt.Sprintf("ver=%s", ann.Version),
	}

	pkt := buildMDNS("proxy-node", "_proxy._tcp.local.", ip, port, txtRecords)
	goodbye := buildMDNSGoodbye("proxy-node", "_proxy._tcp.local.", port)

	return &MdnsAnnouncer{
		pkt:      pkt,
		goodbye:  goodbye,
		stopChan: make(chan struct{}),
		bindIP:   ip,
	}
}

func (m *MdnsAnnouncer) Start() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.running {
		return fmt.Errorf("mdns announcer already running")
	}
	m.running = true

	// ✅ 核心修复：绑定到选定内网IP，不再绑定0.0.0.0，消除 no route to host
	bindAddr := &net.UDPAddr{IP: m.bindIP, Port: 0}
	fmt.Printf("[mdns announcer] binding to %s\n", bindAddr.String())
	conn, err := net.ListenUDP("udp4", bindAddr)
	if err != nil {
		return fmt.Errorf("listen udp on %s failed: %w", m.bindIP, err)
	}

	if _, err := conn.WriteToUDP(m.pkt, mdnsMulticast); err != nil {
		fmt.Printf("[mdns] first announce send err: %v\n", err)
	}
	fmt.Println("[mdns announcer] started, first announce sent")

	go func() {
		defer conn.Close()
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if _, err := conn.WriteToUDP(m.pkt, mdnsMulticast); err != nil {
					fmt.Printf("[mdns] periodic announce err: %v\n", err)
				}
			case <-m.stopChan:
				_, _ = conn.WriteToUDP(m.goodbye, mdnsMulticast)
				fmt.Println("[mdns announcer] send goodbye, stopped")
				return
			}
		}
	}()
	return nil
}

func (m *MdnsAnnouncer) Stop() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.running {
		return nil
	}
	m.running = false
	close(m.stopChan)
	return nil
}

func buildMDNS(instance, service string, ip net.IP, port int, txt []string) []byte {
	buf := make([]byte, 0, 512)
	// DNS Header
	buf = append(buf, 0x00, 0x00) // ID=0
	buf = append(buf, 0x84, 0x00) // QR=1 AA=1
	buf = append(buf, 0x00, 0x00) // QDCOUNT=0
	buf = append(buf, 0x00, 0x04) // ANCOUNT=4: PTR,SRV,A,TXT
	buf = append(buf, 0x00, 0x00) // NSCOUNT=0
	buf = append(buf, 0x00, 0x00) // ARCOUNT=0

	// 完整实例域名：<instance>.<service>
	instFull := instance + "." + service
	hostName := instance + ".local."

	// ---------------------- 1. PTR RECORD (TYPE=12) service -> instFull
	{
		name := encodeDNSName(service)
		buf = append(buf, name...)
		buf = append(buf, 0x00, 0x0C)             // TYPE PTR=12
		buf = append(buf, 0x80, 0x01)             // CLASS 0x8001 mDNS
		buf = append(buf, 0x00, 0x00, 0x00, 0x78) // TTL=120
		rd := encodeDNSName(instFull)
		buf = append(buf, byte(len(rd)>>8), byte(len(rd)))
		buf = append(buf, rd...)
	}

	// ---------------------- 2. SRV RECORD (TYPE=33) instFull -> hostName + port
	{
		name := encodeDNSName(instFull)
		buf = append(buf, name...)
		buf = append(buf, 0x00, 0x21)             // TYPE SRV=33
		buf = append(buf, 0x80, 0x01)             // CLASS 0x8001
		buf = append(buf, 0x00, 0x00, 0x00, 0x78) // TTL=120
		// SRV RDATA: prio(2),weight(2),port(2),target(hostName)
		var srvRd []byte
		srvRd = append(srvRd, 0x00, 0x00)                // priority
		srvRd = append(srvRd, 0x00, 0x00)                // weight
		srvRd = append(srvRd, byte(port>>8), byte(port)) // port big-endian
		srvRd = append(srvRd, encodeDNSName(hostName)...)
		// ✅ 动态RDLength，不再写死0x0C！
		buf = append(buf, byte(len(srvRd)>>8), byte(len(srvRd)))
		buf = append(buf, srvRd...)
	}

	// ---------------------- 3. A RECORD (TYPE=1) hostName -> ip
	{
		name := encodeDNSName(hostName)
		buf = append(buf, name...)
		buf = append(buf, 0x00, 0x01)             // TYPE A=1
		buf = append(buf, 0x80, 0x01)             // CLASS 0x8001
		buf = append(buf, 0x00, 0x00, 0x00, 0x78) // TTL=120
		rd := ip.To4()
		buf = append(buf, byte(len(rd)>>8), byte(len(rd)))
		buf = append(buf, rd...)
	}

	// ---------------------- 4. TXT RECORD (TYPE=16) instFull 【和SRV同名！】
	{
		name := encodeDNSName(instFull)
		buf = append(buf, name...)
		buf = append(buf, 0x00, 0x10)             // TYPE TXT=16
		buf = append(buf, 0x80, 0x01)             // CLASS 0x8001
		buf = append(buf, 0x00, 0x00, 0x00, 0x78) // TTL=120
		txtPayload := make([]byte, 0, 256)
		for _, s := range txt {
			txtPayload = append(txtPayload, byte(len(s)))
			txtPayload = append(txtPayload, s...)
		}
		buf = append(buf, byte(len(txtPayload)>>8), byte(len(txtPayload)))
		buf = append(buf, txtPayload...)
	}

	return buf
}

func buildMDNSGoodbye(instance, service string, port int) []byte {
	buf := make([]byte, 0, 256)
	// Header
	buf = append(buf, 0x00, 0x00)
	buf = append(buf, 0x84, 0x00)
	buf = append(buf, 0x00, 0x00)
	buf = append(buf, 0x00, 0x03) // PTR,SRV,A
	buf = append(buf, 0x00, 0x00)
	buf = append(buf, 0x00, 0x00)

	instFull := instance + "." + service
	hostName := instance + ".local."

	// PTR goodbye, TTL=0
	{
		name := encodeDNSName(service)
		buf = append(buf, name...)
		buf = append(buf, 0x00, 0x0C)
		buf = append(buf, 0x80, 0x01)
		buf = append(buf, 0x00, 0x00, 0x00, 0x00) // TTL=0
		rd := encodeDNSName(instFull)
		buf = append(buf, byte(len(rd)>>8), byte(len(rd)))
		buf = append(buf, rd...)
	}
	// SRV goodbye, TTL=0
	{
		name := encodeDNSName(instFull)
		buf = append(buf, name...)
		buf = append(buf, 0x00, 0x21)
		buf = append(buf, 0x80, 0x01)
		buf = append(buf, 0x00, 0x00, 0x00, 0x00)
		var srvRd []byte
		srvRd = append(srvRd, 0x00, 0x00)
		srvRd = append(srvRd, 0x00, 0x00)
		srvRd = append(srvRd, byte(port>>8), byte(port))
		srvRd = append(srvRd, encodeDNSName(hostName)...)
		buf = append(buf, byte(len(srvRd)>>8), byte(len(srvRd)))
		buf = append(buf, srvRd...)
	}
	// A goodbye, TTL=0
	{
		name := encodeDNSName(hostName)
		buf = append(buf, name...)
		buf = append(buf, 0x00, 0x01)
		buf = append(buf, 0x80, 0x01)
		buf = append(buf, 0x00, 0x00, 0x00, 0x00)
		rd := net.ParseIP("0.0.0.0").To4() // ip不关键，TTL=0即可
		buf = append(buf, byte(len(rd)>>8), byte(len(rd)))
		buf = append(buf, rd...)
	}
	return buf
}

// ==================== Finder 发现客户端（使用标准库 ListenMulticastUDP） ====================
type MdnsFinder struct {
	mu       sync.Mutex
	resultCh chan *TunnelAnnounce
	stopCh   chan struct{}
	running  bool
	cache    map[string]*foundEntry
	iface    *net.Interface
}

type foundEntry struct {
	ann    *TunnelAnnounce
	expire time.Time
}

func NewMdnsFinder() (Finder, error) {
	ip, err := getLocalIPv4()
	if err != nil {
		return nil, err
	}
	iface, err := findInterfaceByIP(ip)
	if err != nil {
		return nil, err
	}
	return &MdnsFinder{
		resultCh: make(chan *TunnelAnnounce, 8),
		stopCh:   make(chan struct{}),
		cache:    make(map[string]*foundEntry),
		iface:    iface,
	}, nil
}

func (f *MdnsFinder) Start(ctx context.Context) (<-chan *TunnelAnnounce, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.running {
		return nil, fmt.Errorf("finder already running")
	}
	f.running = true

	// ✅ 标准库原生组播监听：自动加入224.0.0.251组播组，绑定指定网卡
	conn, err := net.ListenMulticastUDP("udp4", f.iface, mdnsMulticast)
	if err != nil {
		return nil, fmt.Errorf("finder ListenMulticastUDP failed: %w", err)
	}
	_ = conn.SetReadBuffer(4096)

	go f.readLoop(ctx, conn)
	go f.queryLoop(ctx, conn)
	return f.resultCh, nil
}

func (f *MdnsFinder) Stop() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.running {
		return nil
	}
	f.running = false
	close(f.stopCh)
	close(f.resultCh)
	return nil
}

func (f *MdnsFinder) queryLoop(ctx context.Context, conn *net.UDPConn) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	queryPkt := buildQuery("_proxy._tcp.local.")
	for {
		select {
		case <-ctx.Done():
			return
		case <-f.stopCh:
			return
		case <-ticker.C:
			_, _ = conn.WriteToUDP(queryPkt, mdnsMulticast)
			f.mu.Lock()
			now := time.Now()
			for k, v := range f.cache {
				if now.After(v.expire) {
					delete(f.cache, k)
				}
			}
			f.mu.Unlock()
		}
	}
}

func (f *MdnsFinder) readLoop(ctx context.Context, conn *net.UDPConn) {
	defer conn.Close()
	buf := make([]byte, 1500)
	for {
		select {
		case <-ctx.Done():
			return
		case <-f.stopCh:
			return
		default:
		}
		n, _, err := conn.ReadFromUDP(buf)
		if err != nil {
			continue
		}
		recs, err := parseDNSPacket(buf[:n])
		if err != nil {
			continue
		}
		svc := parseServiceRecords(recs)
		if svc == nil {
			continue
		}
		instName := svc.Instance
		f.mu.Lock()
		if svc.TTL == 0 {
			delete(f.cache, instName)
			f.mu.Unlock()
			continue
		}
		exp := time.Now().Add(time.Duration(svc.TTL) * time.Second)
		old, exist := f.cache[instName]
		if !exist || old.ann.QUICAddr != svc.Ann.QUICAddr {
			f.cache[instName] = &foundEntry{ann: svc.Ann, expire: exp}
			select {
			case f.resultCh <- svc.Ann:
			default:
			}
		} else {
			old.expire = exp
		}
		f.mu.Unlock()
	}
}

func buildQuery(service string) []byte {
	buf := make([]byte, 0, 256)
	buf = append(buf, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0)
	buf = append(buf, encodeDNSName(service)...)
	buf = append(buf, 0x00, 0x0c)
	buf = append(buf, 0x00, 0x01)
	return buf
}

type dnsRecord struct {
	Name string
	Type uint16
	TTL  uint32
	Data []byte
}

func parseDNSPacket(pkt []byte) ([]dnsRecord, error) {
	if len(pkt) < 12 {
		return nil, fmt.Errorf("too short")
	}
	ancount := binary.BigEndian.Uint16(pkt[6:8])
	off := 12
	_, off, err := decodeDNSName(pkt, off)
	if err != nil {
		return nil, err
	}
	off += 4

	var recs []dnsRecord
	for i := 0; i < int(ancount); i++ {
		name, off, err := decodeDNSName(pkt, off)
		if err != nil {
			return nil, err
		}
		if off+10 > len(pkt) {
			return nil, fmt.Errorf("overflow")
		}
		typ := binary.BigEndian.Uint16(pkt[off : off+2])
		class := binary.BigEndian.Uint16(pkt[off+2 : off+4])
		ttl := binary.BigEndian.Uint32(pkt[off+4 : off+8])
		rdlen := binary.BigEndian.Uint16(pkt[off+8 : off+10])
		off += 10
		if off+int(rdlen) > len(pkt) {
			return nil, fmt.Errorf("rdlen overflow")
		}
		rdata := pkt[off : off+int(rdlen)]
		off += int(rdlen)
		if class == 1 {
			recs = append(recs, dnsRecord{Name: name, Type: typ, TTL: ttl, Data: rdata})
		}
	}
	return recs, nil
}

func decodeDNSName(pkt []byte, offset int) (string, int, error) {
	var name []string
	ptrVisited := make(map[int]bool)
	for {
		if offset >= len(pkt) {
			return "", offset, fmt.Errorf("eof")
		}
		labelLen := pkt[offset]
		if labelLen == 0 {
			offset++
			break
		}
		if (labelLen & 0xC0) == 0xC0 {
			if offset+1 >= len(pkt) {
				return "", offset, fmt.Errorf("bad ptr")
			}
			ptr := int((uint16(labelLen&0x3F) << 8) | uint16(pkt[offset+1]))
			if ptrVisited[ptr] {
				return "", offset, fmt.Errorf("loop ptr")
			}
			ptrVisited[ptr] = true
			sub, _, err := decodeDNSName(pkt, ptr)
			if err != nil {
				return "", offset, err
			}
			name = append(name, sub)
			offset += 2
			break
		}
		offset++
		if offset+int(labelLen) > len(pkt) {
			return "", offset, fmt.Errorf("label overflow")
		}
		name = append(name, string(pkt[offset:offset+int(labelLen)]))
		offset += int(labelLen)
	}
	if len(name) == 0 {
		return ".", offset, nil
	}
	return strings.Join(name, "."), offset, nil
}

type serviceParseResult struct {
	Instance string
	TTL      uint32
	Ann      *TunnelAnnounce
}

func parseServiceRecords(recs []dnsRecord) *serviceParseResult {
	var srvRec *dnsRecord
	var txtRec *dnsRecord
	for _, r := range recs {
		switch r.Type {
		case 0x21:
			srvRec = &r
		case 0x10:
			txtRec = &r
		}
	}
	if srvRec == nil {
		return nil
	}
	port := binary.BigEndian.Uint16(srvRec.Data[4:6])
	targetName, _, err := decodeDNSName(srvRec.Data, 6)
	if err != nil {
		return nil
	}
	ann := &TunnelAnnounce{}
	ann.QUICAddr = fmt.Sprintf("%s:%d", targetName, port)
	if txtRec != nil {
		pos := 0
		for pos < len(txtRec.Data) {
			l := int(txtRec.Data[pos])
			pos++
			if pos+l > len(txtRec.Data) {
				break
			}
			kv := string(txtRec.Data[pos : pos+l])
			pos += l
			parts := strings.SplitN(kv, "=", 2)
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
	}
	instName := srvRec.Name
	ttl := srvRec.TTL
	return &serviceParseResult{
		Instance: instName,
		TTL:      ttl,
		Ann:      ann,
	}
}

// ==================== 公共工具函数 ====================
func encodeDNSName(name string) []byte {
	buf := make([]byte, 0, 128)
	parts := strings.Split(name, ".")
	for _, p := range parts {
		if p == "" {
			continue
		}
		buf = append(buf, byte(len(p)))
		buf = append(buf, p...)
	}
	buf = append(buf, 0x00)
	return buf
}

func findInterfaceByIP(targetIP net.IP) (*net.Interface, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	for _, ifc := range ifaces {
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			if ipnet.IP.Equal(targetIP) {
				return &ifc, nil
			}
		}
	}
	return nil, fmt.Errorf("interface not found for ip %s", targetIP)
}
