package core

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"time"
)

// Http2PostTunnel 同时支持 H2 CONNECT 和 POST Tunnel 两种模式
type Http2PostTunnel struct {
	mu            sync.Mutex
	listener      net.Listener
	server        *http.Server
	addr          string
	acceptCh      chan net.Conn // AcceptStream 拿连接
	multiplexable bool          // true = H2 CONNECT；false = POST Tunnel
}

// NewHTTP2Server
// multiplexable=true: H2 CONNECT（原生多路）
// multiplexable=false: POST /tunnel 单管道（配合 mux.go）
func NewHTTP2Server(ctx context.Context, addr string, multiplexable bool) *Http2PostTunnel {
	return &Http2PostTunnel{
		addr:          addr,
		acceptCh:      make(chan net.Conn, 16),
		multiplexable: multiplexable,
	}
}

func (s *Http2PostTunnel) Multiplexable() bool {
	return s.multiplexable
}

func (s *Http2PostTunnel) OpenStream(ctx context.Context) (net.Conn, error) {
	return nil, errors.New("server side: use AcceptStream instead")
}

func (s *Http2PostTunnel) AcceptStream(ctx context.Context) (net.Conn, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case conn, ok := <-s.acceptCh:
		if !ok {
			return nil, errors.New("transport closed")
		}
		return conn, nil
	}
}

// ServeTLS 增加ctx，优雅关闭，和 quic / ssh2 签名对齐
func (s *Http2PostTunnel) ServeTLS(ctx context.Context, cert tls.Certificate) (port int, err error) {
	s.mu.Lock()
	if s.server != nil {
		s.mu.Unlock()
		return 0, errors.New("already serving")
	}
	mux := http.NewServeMux()
	if s.multiplexable {
		mux.HandleFunc("/", s.connectHandler)
	} else {
		mux.HandleFunc("/tunnel", s.tunnelHandler)
	}
	tlsCfg := &tls.Config{
		Certificates: []tls.Certificate{cert},
		NextProtos:   []string{"h2"},
	}
	lis, err := tls.Listen("tcp", s.addr, tlsCfg)
	if err != nil {
		s.mu.Unlock()
		return 0, err
	}
	s.listener = lis
	s.server = &http.Server{
		Handler: mux,
	}

	// 只提取端口，不再返回完整地址字符串
	tcpAddr, ok := lis.Addr().(*net.TCPAddr)
	if !ok {
		s.mu.Unlock()
		return 0, fmt.Errorf("http2 listener addr is not TCPAddr")
	}
	port = tcpAddr.Port
	s.mu.Unlock()

	// ctx取消时执行shutdown
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = s.server.Shutdown(shutdownCtx)
	}()

	// Serve 放到后台，不再阻塞返回
	go func() {
		errServe := s.server.Serve(lis)
		if errServe != nil && errServe != http.ErrServerClosed {
			fmt.Printf("[http2] serve error: %v\n", errServe)
		}
	}()

	return port, nil
}

func (s *Http2PostTunnel) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.server != nil {
		_ = s.server.Close()
	}
	if s.listener != nil {
		_ = s.listener.Close()
	}
	close(s.acceptCh)
	return nil
}

// connectHandler H2 CONNECT 原生多路
func (s *Http2PostTunnel) connectHandler(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if rec := recover(); rec != nil {
			http.Error(w, "panic", http.StatusInternalServerError)
		}
	}()
	if r.Method != http.MethodConnect {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "hijack not supported", http.StatusInternalServerError)
		return
	}
	conn, rw, err := hj.Hijack()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	// 200 Connection established
	_, _ = rw.WriteString("HTTP/1.1 200 Connection established\r\n\r\n")
	_ = rw.Flush()

	select {
	case s.acceptCh <- conn:
	default:
		_ = conn.Close()
	}
}

// tunnelHandler POST /tunnel 单管道，配合 StreamMux
func (s *Http2PostTunnel) tunnelHandler(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if rec := recover(); rec != nil {
			w.WriteHeader(http.StatusInternalServerError)
		}
	}()
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	_, ok := w.(http.Flusher)
	if !ok {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	sw := &streamWrapper{
		r: r.Body,
		w: w,
	}
	select {
	case s.acceptCh <- sw:
	default:
		_ = sw.Close()
		return
	}
	<-r.Context().Done()
}

// streamWrapper 适配 POST tunnel，实现 net.Conn
type streamWrapper struct {
	r io.ReadCloser
	w io.Writer
}

func (sw *streamWrapper) Read(p []byte) (int, error) {
	return sw.r.Read(p)
}

func (sw *streamWrapper) Write(p []byte) (int, error) {
	n, err := sw.w.Write(p)
	if err != nil {
		return n, err
	}
	if fl, ok := sw.w.(http.Flusher); ok {
		fl.Flush()
	}
	return n, nil
}

func (sw *streamWrapper) Close() error {
	return sw.r.Close()
}

func (sw *streamWrapper) LocalAddr() net.Addr                 { return nil }
func (sw *streamWrapper) RemoteAddr() net.Addr                { return nil }
func (sw *streamWrapper) SetDeadline(tm time.Time) error      { return nil }
func (sw *streamWrapper) SetReadDeadline(tm time.Time) error  { return nil }
func (sw *streamWrapper) SetWriteDeadline(tm time.Time) error { return nil }

var _ Tunnel = (*Http2PostTunnel)(nil)
var _ net.Conn = (*streamWrapper)(nil)
