package discovery

import (
	"encoding/base64"
	"encoding/json"
	"net"
	"strings"
	"time"
)

const (
	port            = 10086
	xorKey          = "proxyserver007"
	shiftBits       = 3
	dupFilterWindow = 1500 * time.Millisecond
	mdnsServiceName = "_herix._udp"
	mdnsDomain      = "local."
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
