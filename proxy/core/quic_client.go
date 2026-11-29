package core

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/quic-go/quic-go"
)

type QUICTransport struct {
	conn    *quic.Conn
	mu      sync.Mutex
	target  string
	tlsConf *tls.Config
}

func NewQUICClientTransport(addr string, tlsConf *tls.Config) (Transport, error) {
	if tlsConf == nil {
		tlsConf = &tls.Config{InsecureSkipVerify: true}
	}
	has := false
	for _, np := range tlsConf.NextProtos {
		if np == "quic-tunnel" {
			has = true
			break
		}
	}
	if !has {
		tlsConf.NextProtos = append(tlsConf.NextProtos, "quic-tunnel")
	}
	qt := &QUICTransport{
		target:  addr,
		tlsConf: tlsConf,
	}
	// 初次拨号
	if err := qt.dial(); err != nil {
		return nil, err
	}
	return qt, nil
}

func (q *QUICTransport) dial() error {
	q.mu.Lock()
	defer q.mu.Unlock()

	quicCfg := &quic.Config{
		MaxIdleTimeout:  120 * time.Second,
		KeepAlivePeriod: 15 * time.Second,
	}
	conn, err := quic.DialAddr(context.Background(), q.target, q.tlsConf, quicCfg)
	if err != nil {
		return err
	}
	q.conn = conn
	return nil
}

func (q *QUICTransport) OpenStream(ctx context.Context) (net.Conn, error) {
	q.mu.Lock()
	conn := q.conn
	q.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	s, err := conn.OpenStreamSync(ctx)
	if err == nil {
		return &quicStreamConn{stream: s, conn: conn}, nil
	}

	// OpenStream失败：判定连接已损坏，重建连接
	fmt.Printf("[quic] conn broken, try reconnect: %v\n", err)
	_ = conn.CloseWithError(0, "reconnect")
	if err := q.dial(); err != nil {
		fmt.Printf("[quic] reconnect failed: %v\n", err)
		return nil, err
	}
	// 拿新连接开流
	q.mu.Lock()
	newConn := q.conn
	q.mu.Unlock()
	s, err = newConn.OpenStreamSync(ctx)
	if err != nil {
		return nil, err
	}
	return &quicStreamConn{stream: s, conn: newConn}, nil
}

// quicStreamConn 包装 QUIC Stream，正确实现 net.Conn
type quicStreamConn struct {
	stream *quic.Stream
	conn   *quic.Conn // 持有底层 Conn 以获取地址信息
}

func (qc *quicStreamConn) Read(p []byte) (int, error)  { return qc.stream.Read(p) }
func (qc *quicStreamConn) Write(p []byte) (int, error) { return qc.stream.Write(p) }
func (qc *quicStreamConn) Close() error                { return qc.stream.Close() }

// ✅ 修复：返回真实地址而非 nil
func (qc *quicStreamConn) LocalAddr() net.Addr {
	if qc.conn != nil {
		return qc.conn.LocalAddr()
	}
	return &net.TCPAddr{}
}

func (qc *quicStreamConn) RemoteAddr() net.Addr {
	if qc.conn != nil {
		return qc.conn.RemoteAddr()
	}
	return &net.TCPAddr{}
}

func (qc *quicStreamConn) SetDeadline(t time.Time) error      { return qc.stream.SetDeadline(t) }
func (qc *quicStreamConn) SetReadDeadline(t time.Time) error  { return qc.stream.SetReadDeadline(t) }
func (qc *quicStreamConn) SetWriteDeadline(t time.Time) error { return qc.stream.SetWriteDeadline(t) }

func (q *QUICTransport) AcceptStream(ctx context.Context) (net.Conn, error) {
	return nil, errors.New("quic client cannot accept stream")
}

func (q *QUICTransport) Multiplexable() bool { return true }

func (q *QUICTransport) Close() error {
	return q.conn.CloseWithError(0, "")
}
