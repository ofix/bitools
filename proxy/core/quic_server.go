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

	// 读取目标地址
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

	remote, err := net.Dial("tcp", target)
	if err != nil {
		fmt.Printf("[stream] dial %s err: %v\n", target, err)
		return
	}
	defer remote.Close()
	fmt.Printf("[stream] dial ok: %s\n", target)

	// ✅ 修复：任一方向结束后立即关闭两端，避免死锁
	var once sync.Once
	closeAll := func() {
		once.Do(func() {
			st.Close()
			remote.Close()
		})
	}

	var wg sync.WaitGroup
	wg.Add(2)

	// 上行：stream → remote
	go func() {
		defer wg.Done()
		io.Copy(remote, st)
		closeAll() // 上行结束，关闭两端
	}()

	// 下行：remote → stream
	go func() {
		defer wg.Done()
		io.Copy(st, remote)
		closeAll() // 下行结束，关闭两端
	}()

	wg.Wait()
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
