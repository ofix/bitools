// forward.go
package forward

import (
	"context"
	"errors"
	"fmt"
	"net"
	"proxy/core"
	"strings"
	"sync"
	"syscall"
)

// 代理设置，代理协议+代理端口
type ProxySpec struct {
	Proto string
	Port  int
}

type ProxyHandler struct {
	sw     *core.TunnelSwitcher
	mu     sync.Mutex
	muxMap map[core.Tunnel]*core.StreamMux
	// 直通白名单：网段列表和域名匹配
	directIPNets         []*net.IPNet
	directDomainPatterns []string
}

// StreamDirectMarker 能力标记：是否为直通裸流
type StreamDirectMarker interface {
	IsDirectStream() bool
}

// directConnWrapper 包装原生 net.Conn，标记为直通流
type directConnWrapper struct {
	net.Conn
}

func (d *directConnWrapper) IsDirectStream() bool {
	return true
}

func NewProxyHandler(sw *core.TunnelSwitcher) *ProxyHandler {
	return &ProxyHandler{
		sw:     sw,
		muxMap: make(map[core.Tunnel]*core.StreamMux),
	}
}

// SetDirectWhitelist 批量设置直通白名单
// 支持：CIDR(172.26.0.0/16)、单个IP、10.46.*、*.greatwall.com.cn
func (s *ProxyHandler) SetDirectWhitelist(rules []string) error {
	var ipNets []*net.IPNet
	var domainPatterns []string

	for _, raw := range rules {
		rule := strings.TrimSpace(raw)
		if rule == "" {
			continue
		}

		// *.xxx 域名通配
		if strings.HasPrefix(rule, "*.") {
			domainPatterns = append(domainPatterns, rule)
			continue
		}

		// 末尾 * 的 IP 简写，如 10.46.*
		if strings.HasSuffix(rule, ".*") {
			cidr, err := expandIPStarToCIDR(rule)
			if err != nil {
				return fmt.Errorf("expand ip star %q failed: %w", rule, err)
			}
			_, ipNet, err := net.ParseCIDR(cidr)
			if err != nil {
				return fmt.Errorf("parse expanded cidr %q failed: %w", cidr, err)
			}
			ipNets = append(ipNets, ipNet)
			continue
		}

		// 标准 CIDR
		_, ipNet, err := net.ParseCIDR(rule)
		if err != nil {
			// 尝试单个 IP，转为 /32 /128
			ip := net.ParseIP(rule)
			if ip == nil {
				return fmt.Errorf("invalid rule %q: not cidr,ip,ip-star,domain wildcard", rule)
			}
			var mask net.IPMask
			if ip.To4() != nil {
				mask = net.CIDRMask(32, 32)
			} else {
				mask = net.CIDRMask(128, 128)
			}
			ipNet = &net.IPNet{IP: ip, Mask: mask}
		}
		ipNets = append(ipNets, ipNet)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.directIPNets = ipNets
	s.directDomainPatterns = domainPatterns
	fmt.Printf("DEBUG loaded ip nets count=%d, domain patterns=%#v\n", len(s.directIPNets), s.directDomainPatterns)
	return nil
}

// expandIPStarToCIDR 10.46.* → 10.46.0.0/16
// 仅支持末尾一个 *
func expandIPStarToCIDR(s string) (string, error) {
	part := strings.TrimSuffix(s, ".*")
	seg := strings.Split(part, ".")
	if len(seg) < 1 || len(seg) > 4 {
		return "", fmt.Errorf("invalid ip star segments")
	}
	maskLen := len(seg) * 8
	// 再补齐到 4 段
	for i := len(seg); i < 4; i++ {
		seg = append(seg, "0")
	}
	prefix := strings.Join(seg, ".")
	if maskLen < 0 || maskLen > 32 {
		return "", fmt.Errorf("mask length out of range")
	}
	return fmt.Sprintf("%s/%d", prefix, maskLen), nil
}

// matchDomain 简单后缀匹配 *.greatwall.com.cn
// 注意：不会匹配 greatwall.com.cn 本身，如需放行根域名要额外加一条
func matchDomain(host, pattern string) bool {
	if !strings.HasPrefix(pattern, "*.") {
		return false
	}
	suffix := strings.TrimPrefix(pattern, "*")
	return strings.HasSuffix(host, suffix)
}

func isWindowsConnAbortErr(err error) bool {
	var se syscall.Errno
	if ok := errors.As(err, &se); ok {
		// WSAECONNABORTED = 10053
		return se == 10053
	}
	return false
}

// isDirectTarget 判断目标是否直通
func (s *ProxyHandler) isDirectTarget(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	ip := net.ParseIP(host)

	s.mu.Lock()
	defer s.mu.Unlock()

	if ip != nil {
		for _, r := range s.directIPNets {
			if r.Contains(ip) {
				return true
			}
		}
		return false
	}

	// 域名匹配
	for _, pat := range s.directDomainPatterns {
		if matchDomain(host, pat) {
			return true
		}
	}
	return false
}

// GetProxyStream 每次请求流时实时取当前隧道
func (h *ProxyHandler) GetProxyStream(ctx context.Context, targetAddr string) (net.Conn, error) {
	if h.isDirectTarget(targetAddr) {
		dialer := net.Dialer{}
		conn, err := dialer.DialContext(ctx, "tcp", targetAddr)
		if err != nil {
			return nil, fmt.Errorf("direct dial %s failed: %w", targetAddr, err)
		}
		// 包装，带上直通标记
		return &directConnWrapper{Conn: conn}, nil
	}
	tun := h.sw.GetTunnel()
	if tun == nil {
		return nil, fmt.Errorf("no tunnel selected")
	}

	if tun.Multiplexable() {
		// QUIC / HTTP2 / SSH 原生多路复用，直接开流
		return tun.OpenStream(ctx)
	}

	// 非多路复用隧道，每个隧道单独一个 StreamMux
	h.mu.Lock()
	defer h.mu.Unlock()

	mux, ok := h.muxMap[tun]
	if !ok {
		mux = core.NewStreamMux(tun)
		if err := mux.BindTunnel(tun); err != nil {
			return nil, err
		}
		h.muxMap[tun] = mux
	}
	return mux.OpenMuxStream()
}

// HTTPS 代理特有的代理证书
var proxyCertBundle *core.ProxyCertBundle

// 设置 HTTPS 代理证书
func SetHttpsProxyTLSCert(bundle *core.ProxyCertBundle) {
	proxyCertBundle = bundle
}

// 读取 HTTPS 代理证书
func GetHttpsProxyTLSCert() *core.ProxyCertBundle {
	return proxyCertBundle
}

// 代理生命周期管理器
type ProxyRunner struct {
	mu        sync.Mutex
	listeners []net.Listener
}

func NewProxyRunner() *ProxyRunner {
	return &ProxyRunner{}
}

func (r *ProxyRunner) addListener(ln net.Listener) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.listeners = append(r.listeners, ln)
}

// 这里优先使用全局保存的证书，同时支持外部传入（兼容两套方式）
func (r *ProxyRunner) StartProxyServer(h *ProxyHandler, spec ProxySpec, certBundle *core.ProxyCertBundle) (int, error) {
	var (
		port int
		ln   net.Listener
		err  error
	)
	// 优先外部传入；没有传就用全局 SetHttpsProxyTLSCert 设置的
	usedCert := certBundle
	if usedCert == nil {
		usedCert = GetHttpsProxyTLSCert()
	}

	switch spec.Proto {
	case "socks5":
		port, ln, err = ServeSocks5(h, spec.Port)
	case "connect":
		port, ln, err = ServeConnect(h, spec.Port)
	case "connect-tls":
		port, ln, err = ServeConnectTLS(h, usedCert, spec.Port)
	default:
		return 0, fmt.Errorf("unknown proxy proto: %s", spec.Proto)
	}
	if err != nil {
		return 0, err
	}
	r.addListener(ln)
	return port, nil
}

func (r *ProxyRunner) StartProxyServers(sw *core.TunnelSwitcher, specs []ProxySpec, whitelist []string, certBundle *core.ProxyCertBundle) error {
	handler := NewProxyHandler(sw)
	if err := handler.SetDirectWhitelist(whitelist); err != nil {
		return fmt.Errorf("setup direct whitelist failed: %w", err)
	}
	for _, spec := range specs {
		_, err := r.StartProxyServer(handler, spec, certBundle)
		if err != nil {
			r.ShutdownProxyServers()
			return err
		}
	}
	return nil
}

func (r *ProxyRunner) ShutdownProxyServers() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, ln := range r.listeners {
		_ = ln.Close()
	}
}
