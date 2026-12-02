package core

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"time"

	"github.com/quic-go/quic-go"
)

func handleTunnelStream(stream io.ReadWriteCloser) {
	var lenBuf [2]byte
	_, err := io.ReadFull(stream, lenBuf[:])
	if err != nil {
		fmt.Printf("[stream] read len failed: %v\n", err)
		return
	}
	addrLen := binary.BigEndian.Uint16(lenBuf[:])
	if addrLen == 0 || addrLen > 256 {
		fmt.Println("[stream] bad addr len")
		return
	}
	addrBuf := make([]byte, addrLen)
	_, err = io.ReadFull(stream, addrBuf)
	if err != nil {
		fmt.Printf("[stream] read target failed: %v\n", err)
		return
	}
	target := string(addrBuf)
	fmt.Printf("[stream] dial target: %s\n", target)

	remote, err := net.DialTimeout("tcp4", target, 5*time.Second)
	if err != nil {
		fmt.Printf("[stream] dial %s err: %v\n", target, err)
		return
	}
	fmt.Printf("[stream] dial ok: %s\n", target)
	defer remote.Close()

	downCh := make(chan struct{})
	upCh := make(chan struct{})

	// 上行：stream -> remote
	go func() {
		_, _ = io.Copy(remote, stream)
		if tc, ok := remote.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
		close(upCh)
	}()

	// 下行：remote -> stream
	go func() {
		_, _ = io.Copy(stream, remote)
		close(downCh)
	}()

	select {
	case <-downCh:
		t := time.NewTimer(500 * time.Millisecond)
		select {
		case <-upCh:
			t.Stop()
		case <-t.C:
		}
	case <-upCh:
		<-downCh
	}

	_ = stream.Close()
	fmt.Println("[stream] tunnel closed")
}

func NewQuicServer(ctx context.Context, listen string, cert tls.Certificate) (port int, err error) {
	tlsConf := &tls.Config{
		Certificates: []tls.Certificate{cert},
		NextProtos:   []string{"quic-tunnel"},
	}
	quicConfig := &quic.Config{
		InitialPacketSize: 1200,
	}

	listener, err := quic.ListenAddr(listen, tlsConf, quicConfig)
	if err != nil {
		return 0, err
	}

	// 只提取端口，丢弃 [::] / 0.0.0.0 通配IP
	udpAddr, ok := listener.Addr().(*net.UDPAddr)
	if !ok {
		return 0, fmt.Errorf("quic listener addr is not UDPAddr")
	}
	port = udpAddr.Port

	// 后台goroutine跑Accept循环，完全不变
	go func() {
		defer listener.Close()
		for {
			conn, err := listener.Accept(ctx)
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				continue
			}

			go func(c *quic.Conn) {
				defer c.CloseWithError(0, "")
				defer func() {
					if r := recover(); r != nil {
						fmt.Printf("[quic conn] panic recovered: %v\n", r)
					}
				}()

				for {
					s, err := c.AcceptStream(ctx)
					if err != nil {
						return
					}
					go func(st *quic.Stream, parentConn *quic.Conn) {
						defer func() {
							if r := recover(); r != nil {
								fmt.Printf("[quic stream] panic recovered: %v\n", r)
							}
						}()
						qc := &quicStreamConn{
							stream: st,
							conn:   parentConn,
						}
						handleTunnelStream(qc)
					}(s, c)
				}
			}(conn)
		}
	}()

	return port, nil
}
