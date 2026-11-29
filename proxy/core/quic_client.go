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
	conn *quic.Conn
	mu   sync.Mutex
	mux  *StreamMux // 只创建一次，复用
}

func NewQUICClientTransport(addr string, tlsConf *tls.Config) (Transport, error) {
	if tlsConf == nil {
		tlsConf = &tls.Config{
			InsecureSkipVerify: true,
		}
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

	conn, err := quic.DialAddr(context.Background(), addr, tlsConf, nil)
	if err != nil {
		return nil, err
	}
	return &QUICTransport{conn: conn}, nil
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

func (q *QUICTransport) OpenStream(ctx context.Context) (net.Conn, error) {
	s, err := q.conn.OpenStreamSync(ctx)
	if err != nil {
		fmt.Printf("[quic] OpenStreamSync err: %v\n", err)
		return nil, err
	}
	return &quicStreamConn{stream: s, conn: q.conn}, nil
}

func (q *QUICTransport) AcceptStream(ctx context.Context) (net.Conn, error) {
	return nil, errors.New("quic client cannot accept stream")
}

func (q *QUICTransport) Multiplexable() bool { return true }

func (q *QUICTransport) Close() error {
	return q.conn.CloseWithError(0, "")
}
