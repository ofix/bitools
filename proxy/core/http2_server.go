package core

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"sync"
	"time"
)

// HTTP2PostTransport 同时支持 H2 CONNECT 和 POST Tunnel 两种模式
type HTTP2PostTransport struct {
	mu       sync.Mutex
	listener net.Listener
	server   *http.Server
	addr     string
	// 队列：AcceptStream 拿连接
	acceptCh chan net.Conn
	// 模式标记
	multiplexable bool // true = H2 CONNECT；false = POST Tunnel
}

// NewHTTP2Server
// multiplexable=true: H2 CONNECT（原生多路）
// multiplexable=false: POST /tunnel 单管道（配合 mux.go）
func NewHTTP2Server(addr string, multiplexable bool) *HTTP2PostTransport {
	return &HTTP2PostTransport{
		addr:          addr,
		acceptCh:      make(chan net.Conn, 16),
		multiplexable: multiplexable,
	}
}

func (s *HTTP2PostTransport) Multiplexable() bool {
	return s.multiplexable
}

func (s *HTTP2PostTransport) OpenStream(ctx context.Context) (net.Conn, error) {
	return nil, errors.New("server side: use AcceptStream instead")
}

func (s *HTTP2PostTransport) AcceptStream(ctx context.Context) (net.Conn, error) {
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

func (s *HTTP2PostTransport) ServeTLS(cert tls.Certificate) error {
	s.mu.Lock()
	if s.server != nil {
		s.mu.Unlock()
		return errors.New("already serving")
	}
	mux := http.NewServeMux()
	if s.multiplexable {
		// H2 CONNECT 模式
		mux.HandleFunc("/", s.connectHandler)
	} else {
		// POST Tunnel 模式
		mux.HandleFunc("/tunnel", s.tunnelHandler)
	}
	tlsCfg := &tls.Config{
		Certificates: []tls.Certificate{cert},
		NextProtos:   []string{"h2"},
	}
	lis, err := tls.Listen("tcp", s.addr, tlsCfg)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	s.listener = lis
	s.server = &http.Server{
		Handler: mux,
	}
	s.mu.Unlock()
	return s.server.Serve(lis)
}

func (s *HTTP2PostTransport) Close() error {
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
func (s *HTTP2PostTransport) connectHandler(w http.ResponseWriter, r *http.Request) {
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
	defer rw.Flush()
	// 回 200 Connection established
	_, _ = rw.WriteString("HTTP/1.1 200 Connection established\r\n\r\n")
	rw.Flush()
	select {
	case s.acceptCh <- conn:
	default:
		_ = conn.Close()
	}
}

// tunnelHandler POST /tunnel 单管道，配合 StreamMux
func (s *HTTP2PostTransport) tunnelHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	// 先判断是否支持 flush，但是 w 本身保留，不要拆成 fl
	_, ok := w.(http.Flusher)
	if !ok {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	sw := &streamWrapper{
		r: r.Body,
		w: w, // ✅ 直接传 http.ResponseWriter，它同时是 io.Writer + Flusher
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

var _ Transport = (*HTTP2PostTransport)(nil)
var _ net.Conn = (*streamWrapper)(nil)
