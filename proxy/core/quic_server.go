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

func handleTunnelStream(st io.ReadWriteCloser) {
	fmt.Println("[stream] new tunnel stream")

	var lenBuf [2]byte
	_, err := io.ReadFull(st, lenBuf[:])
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
	_, err = io.ReadFull(st, addrBuf)
	if err != nil {
		fmt.Printf("[stream] read target failed: %v\n", err)
		return
	}
	target := string(addrBuf)
	fmt.Printf("[stream] dial target: %s\n", target)

	remote, err := net.DialTimeout("tcp", target, 5*time.Second)
	if err != nil {
		fmt.Printf("[stream] dial %s err: %v\n", target, err)
		return
	}
	fmt.Printf("[stream] dial ok: %s\n", target)
	defer remote.Close()

	downCh := make(chan struct{})
	upCh := make(chan struct{})

	// 上行：stream -> remote（客户端发往网站）
	go func() {
		_, _ = io.Copy(remote, st)
		if tc, ok := remote.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
		close(upCh)
	}()

	// 下行：remote -> stream（网站发往客户端）
	go func() {
		_, _ = io.Copy(st, remote)
		close(downCh)
	}()

	select {
	case <-downCh:
		// 网站先发完，给TLS close_notify留 500ms 窗口
		t := time.NewTimer(500 * time.Millisecond)
		select {
		case <-upCh:
			t.Stop()
		case <-t.C:
		}
	case <-upCh:
		// 客户端先停止发送，等待网站下行自然结束
		<-downCh
	}

	_ = st.Close()
	fmt.Println("[stream] tunnel closed")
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
