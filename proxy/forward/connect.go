package forward

import (
	"bufio"
	"context"
	"encoding/binary"
	"io"
	"net"
	"strings"
	"sync"
)

func ServeConnect(handler *ProxyHandler) (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	port := l.Addr().(*net.TCPAddr).Port

	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go handleConnect(conn, handler)
		}
	}()
	return port, nil
}

func handleConnect(client net.Conn, handler *ProxyHandler) {
	defer client.Close()

	br := bufio.NewReader(client)
	// 读取CONNECT请求行
	reqLine, err := br.ReadString('\n')
	if err != nil {
		return
	}
	parts := strings.Fields(reqLine)
	if len(parts) != 3 || strings.ToUpper(parts[0]) != "CONNECT" {
		return
	}
	targetAddr := parts[1]

	// 读完剩下HTTP header
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return
		}
		if line == "\r\n" || line == "\n" {
			break
		}
	}

	// 返回200
	_, _ = client.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n"))

	ctx := context.Background()
	stream, err := handler.GetProxyStream(ctx)
	if err != nil {
		return
	}
	defer stream.Close()

	// ========== 和远端对齐：2字节大端长度 + addr 二进制包头 =========
	addrBytes := []byte(targetAddr)
	var lenBuf [2]byte
	binary.BigEndian.PutUint16(lenBuf[:], uint16(len(addrBytes)))
	// 先写长度，再写地址
	if _, err := stream.Write(lenBuf[:]); err != nil {
		return
	}
	if _, err := stream.Write(addrBytes); err != nil {
		return
	}

	// 双向拷贝业务流量
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(stream, br)
	}()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(client, stream)
	}()
	wg.Wait()
}
