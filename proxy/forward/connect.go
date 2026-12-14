package forward

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"net"
	"strings"
	"sync"
)

func ServeConnect(handler *ProxyHandler, portArg int) (int, net.Listener, error) {
	addr := fmt.Sprintf("127.0.0.1:%d", portArg)
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return 0, nil, err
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
	fmt.Printf("HTTP_LISTEN_PORT=%d\n", port)
	return port, l, nil
}

func handleConnect(client net.Conn, handler *ProxyHandler) {
	log.Println("[CONNECT] new client incoming")
	defer func() {
		log.Println("[CONNECT] client close")
		_ = client.Close()
	}()

	br := bufio.NewReader(client)
	// 读取请求行
	reqLine, err := br.ReadString('\n')
	log.Printf("[CONNECT] ReadString reqLine=%q, err=%v", reqLine, err)
	if err != nil {
		log.Printf("[CONNECT] read request line failed: %v", err)
		return
	}

	parts := strings.Fields(reqLine)
	if len(parts) != 3 || strings.ToUpper(parts[0]) != "CONNECT" {
		log.Printf("[CONNECT] invalid method, req: %q", reqLine)
		return
	}
	targetAddr := parts[1]
	log.Printf("[CONNECT] targetAddr=%s", targetAddr)

	// 循环读取剩下header直到\r\n
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			log.Printf("[CONNECT] read header line err: %v", err)
			return
		}
		log.Printf("[CONNECT] header line: %q", line)
		if line == "\r\n" || line == "\n" {
			log.Println("[CONNECT] header end")
			break
		}
	}

	// 回复200
	_, err = client.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n"))
	if err != nil {
		log.Printf("[CONNECT] write 200 resp err: %v", err)
		return
	}
	log.Println("[CONNECT] replied 200 ok")

	ctx := context.Background()
	stream, err := handler.GetProxyStream(ctx, targetAddr)
	if err != nil {
		log.Printf("[CONNECT] GetProxyStream error: %v", err)
		return
	}
	log.Println("[CONNECT] get quic stream success")
	defer stream.Close()

	// 写入包头：2字节大端长度 + 地址
	addrBytes := []byte(targetAddr)
	var lenBuf [2]byte
	binary.BigEndian.PutUint16(lenBuf[:], uint16(len(addrBytes)))
	if _, err := stream.Write(lenBuf[:]); err != nil {
		log.Printf("[CONNECT] write len header err: %v", err)
		return
	}
	if _, err := stream.Write(addrBytes); err != nil {
		log.Printf("[CONNECT] write addr header err: %v", err)
		return
	}
	log.Println("[CONNECT] binary header write done, start copy")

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
	log.Println("[CONNECT] tunnel exit")
}
