// forward.go
package forward

import (
	"context"
	"fmt"
	"net"
	"sync"

	"proxy/core"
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
	// 直通白名单：网段列表
	directWhitelist []*net.IPNet
}

func NewProxyHandler(sw *core.TunnelSwitcher) *ProxyHandler {
	return &ProxyHandler{
		sw:     sw,
		muxMap: make(map[core.Tunnel]*core.StreamMux),
	}
}

// SetDirectWhitelist 批量设置白名单，支持 CIDR、单个 IP
// 示例入参：[]string{"172.26.0.0/16","192.168.1.10/32"}
func (s *ProxyHandler) SetDirectWhitelist(cidrs []string) error {
	list := make([]*net.IPNet, 0, len(cidrs))
	for _, cidr := range cidrs {
		_, ipNet, err := net.ParseCIDR(cidr)
		if err != nil {
			return fmt.Errorf("parse cidr %q failed: %w", cidr, err)
		}
		list = append(list, ipNet)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.directWhitelist = list
	return nil
}

// isDirectTarget 判断目标 host:addr 是否命中直通白名单
func (s *ProxyHandler) isDirectTarget(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		// 没有端口，直接拿原地址当 IP
		host = addr
	}
	ip := net.ParseIP(host)
	if ip == nil {
		// 域名，不直通，走隧道
		return false
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, netRange := range s.directWhitelist {
		if netRange.Contains(ip) {
			return true
		}
	}
	return false
}

// GetProxyStream 每次请求流时实时取当前隧道
func (h *ProxyHandler) GetProxyStream(ctx context.Context, targetAddr string) (net.Conn, error) {
	if h.isDirectTarget(targetAddr) {
		// 局域网白名单，直通
		dialer := net.Dialer{}
		conn, err := dialer.DialContext(ctx, "tcp", targetAddr)
		if err != nil {
			return nil, fmt.Errorf("direct dial %s failed: %w", targetAddr, err)
		}
		return conn, nil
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
	handler.SetDirectWhitelist(whitelist)
	for _, spec := range specs {
		port, err := r.StartProxyServer(handler, spec, certBundle)
		if err != nil {
			r.ShutdownProxyServers()
			return err
		}
		fmt.Printf("Proxy %s listen on %d\n", spec.Proto, port)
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
