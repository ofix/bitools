package discovery

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

const (
	xorKey          = "proxyserver007"
	shiftBits       = 3
	dupFilterWindow = 1500 * time.Millisecond
)

// IsPrivateIPv4 RFC1918
func IsPrivateIPv4(ip net.IP) bool {
	ip = ip.To4()
	if ip == nil {
		return false
	}
	if ip[0] == 127 {
		return true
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

// getLocalIPv4 获取第一个可用内网IPv4，跳过虚拟网卡、down网卡、回环
func getLocalIPv4() (net.IP, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var ips []net.IP
	for _, ifc := range ifaces {
		// 跳过未启用网卡
		if ifc.Flags&net.FlagUp == 0 {
			continue
		}
		// macOS 虚拟网卡过滤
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
			if ip == nil || !IsPrivateIPv4(ip) || ip.IsLoopback() {
				continue
			}
			ips = append(ips, ip)
		}
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("no valid private ipv4 for mdns")
	}
	return ips[0], nil
}

func GetLocalIPList() ([]net.IP, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var ips []net.IP
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 {
			continue
		}

		// 过滤列表：macOS 虚拟网卡 + 无线网卡名字特征
		switch ifc.Name {
		case "awdl0", "llw0", "utun0", "utun1", "utun2", "utun3":
			continue
		}
		// 前缀匹配无线网卡
		name := ifc.Name
		if strings.HasPrefix(name, "wlan") ||
			strings.HasPrefix(name, "wlp") ||
			strings.HasPrefix(name, "WLAN") ||
			strings.HasPrefix(name, "Wi-Fi") {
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
			if ip == nil || !IsPrivateIPv4(ip) || ip.IsLoopback() {
				continue
			}
			ips = append(ips, ip)
		}
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("no valid private ipv4 for mdns")
	}
	return ips, nil
}

func BuildAnnounceWithPorts(quicPort, h2Port, sshPort, certServerPort int, ver string) (*TunnelAnnounce, error) {
	lanIP, err := getLocalIPv4()
	if err != nil {
		return nil, err
	}
	return &TunnelAnnounce{
		QUICAddr:       net.JoinHostPort(lanIP.String(), strconv.Itoa(quicPort)),
		HTTP2Addr:      net.JoinHostPort(lanIP.String(), strconv.Itoa(h2Port)),
		SSH2Addr:       net.JoinHostPort(lanIP.String(), strconv.Itoa(sshPort)),
		CertServerAddr: net.JoinHostPort(lanIP.String(), strconv.Itoa(certServerPort)),
		Version:        ver,
	}, nil
}

// CalcBroadcast 计算子网广播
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

func splitN(s, sep string, n int) []string {
	res := make([]string, 0, n)
	for i := 0; i < n-1; i++ {
		idx := strings.Index(s, sep)
		if idx == -1 {
			break
		}
		res = append(res, s[:idx])
		s = s[idx+len(sep):]
	}
	res = append(res, s)
	return res
}
