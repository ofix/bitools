package core

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"time"

	"github.com/quic-go/quic-go"
)

type QUICTransport struct {
	conn *quic.Conn
}

func NewQUICClientTransport(addr string, tlsConf *tls.Config) (Transport, error) {
	if tlsConf == nil {
		tlsConf = &tls.Config{
			InsecureSkipVerify: true,
		}
	}
	// 确保 quic-tunnel 在 NextProtos 里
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
	if !tlsConf.InsecureSkipVerify {
		tlsConf.InsecureSkipVerify = true
	}

	conn, err := quic.DialAddr(context.Background(), addr, tlsConf, nil)
	if err != nil {
		return nil, err
	}
	return &QUICTransport{conn: conn}, nil
}

type quicStreamConn struct {
	stream *quic.Stream
}

func (qc *quicStreamConn) Read(p []byte) (int, error)         { return qc.stream.Read(p) }
func (qc *quicStreamConn) Write(p []byte) (int, error)        { return qc.stream.Write(p) }
func (qc *quicStreamConn) Close() error                       { return qc.stream.Close() }
func (qc *quicStreamConn) LocalAddr() net.Addr                { return nil }
func (qc *quicStreamConn) RemoteAddr() net.Addr               { return nil }
func (qc *quicStreamConn) SetDeadline(t time.Time) error      { return qc.stream.SetDeadline(t) }
func (qc *quicStreamConn) SetReadDeadline(t time.Time) error  { return qc.stream.SetReadDeadline(t) }
func (qc *quicStreamConn) SetWriteDeadline(t time.Time) error { return qc.stream.SetWriteDeadline(t) }

func (q *QUICTransport) OpenStream(ctx context.Context) (net.Conn, error) {
	s, err := q.conn.OpenStreamSync(ctx)
	if err != nil {
		return nil, err
	}
	return &quicStreamConn{stream: s}, nil
}

func (q *QUICTransport) AcceptStream(ctx context.Context) (net.Conn, error) {
	return nil, errors.New("quic client cannot accept stream")
}

func (q *QUICTransport) Multiplexable() bool { return true }

func (q *QUICTransport) Close() error {
	return q.conn.CloseWithError(0, "")
}
