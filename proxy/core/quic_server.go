package core

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"sync"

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
	const maxAddr = 256
	if addrLen <= 0 || addrLen > maxAddr {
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

	remote, err := net.Dial("tcp", target)
	if err != nil {
		fmt.Printf("[stream] dial %s err: %v\n", target, err)
		return
	}
	fmt.Printf("[stream] dial ok: %s\n", target)
	defer remote.Close()

	var wg sync.WaitGroup
	wg.Add(2)

	// st -> remote （客户端上行 → 远端网站）
	go func() {
		defer wg.Done()
		_, _ = io.Copy(remote, st)
		if tc, ok := remote.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
	}()

	// remote -> st （远端网站 → 客户端下行）
	go func() {
		defer wg.Done()
		_, _ = io.Copy(st, remote)
		// ❗ 关键：这里不要立刻 st.Close()！
	}()

	// 等待双向全部拷贝结束
	wg.Wait()
	// 双向都EOF之后，才关闭QUIC stream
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
