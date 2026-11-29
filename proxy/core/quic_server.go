package core

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"fmt"
	"io"
	"net"

	"github.com/quic-go/quic-go"
)

func handleTunnelStream(st io.ReadWriteCloser) {
	defer st.Close() // 兜底清理
	fmt.Println("[stream] new tunnel stream")

	var lenBuf [2]byte
	_, err := io.ReadFull(st, lenBuf[:])
	if err != nil {
		fmt.Printf("[stream] read len failed: %v\n", err)
		return
	}
	addrLen := binary.BigEndian.Uint16(lenBuf[:])
	const maxAddrLen = 256
	if addrLen == 0 || addrLen > maxAddrLen {
		fmt.Printf("[stream] bad addrLen: %d\n", addrLen)
		return
	}
	addrBuf := make([]byte, addrLen)
	_, err = io.ReadFull(st, addrBuf[:])
	if err != nil {
		fmt.Printf("[stream] read addr failed: %v\n", err)
		return
	}
	target := string(addrBuf)
	fmt.Printf("[stream] dial target: %s\n", target)

	remote, err := net.Dial("tcp", target)
	if err != nil {
		fmt.Printf("[stream] dial %s err: %v\n", target, err)
		return
	}
	fmt.Printf("[stream] dial ok: %s\n", target)
	defer remote.Close()

	// QUIC/SSH Channel → TCP
	go func() {
		_, _ = io.Copy(remote, st)
		if tc, ok := remote.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
	}()

	// TCP → QUIC/SSH Channel
	_, _ = io.Copy(st, remote)

	// quic-go: st 如果是 *quic.Stream，Close() = 半关闭写；ssh.Channel 的 Close 也是优雅关闭
	_ = st.Close()
	fmt.Println("[stream] send write-side FIN")
}

func NewQUICServer(listen string, cert tls.Certificate) error {
	tlsConf := &tls.Config{
		Certificates: []tls.Certificate{cert},
		NextProtos:   []string{"quic-tunnel"},
	}
	l, err := quic.ListenAddr(listen, tlsConf, nil)
	if err != nil {
		return err
	}

	for {
		conn, err := l.Accept(context.Background())
		if err != nil {
			continue
		}
		go func(c *quic.Conn) {
			defer c.CloseWithError(0, "")
			for {
				s, err := c.AcceptStream(context.Background())
				if err != nil {
					return
				}
				go handleTunnelStream(s)
			}
		}(conn)
	}
}
