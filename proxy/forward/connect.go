package forward

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"net"
	"net/url"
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
	defer func() {
		log.Println("[HTTP] client close")
		_ = client.Close()
	}()

	br := bufio.NewReader(client)
	reqLine, err := br.ReadString('\n')
	if err != nil {
		log.Printf("[HTTP] read request line failed: %v", err)
		return
	}

	parts := strings.Fields(reqLine)
	if len(parts) != 3 {
		log.Printf("[HTTP] invalid request line: %q", reqLine)
		return
	}

	method := strings.ToUpper(parts[0])
	if method == "CONNECT" {
		handleTunnel(client, br, handler, parts[1])
		return
	}

	// 普通 HTTP 正向代理请求，例如 GET http://www.baidu.com/ HTTP/1.1
	handleHTTPProxy(client, br, handler, parts)
}

// handleTunnel 处理 CONNECT 隧道（HTTPS 等）
func handleTunnel(client net.Conn, br *bufio.Reader, handler *ProxyHandler, targetAddr string) {
	log.Printf("[CONNECT] targetAddr=%s", targetAddr)

	for {
		line, err := br.ReadString('\n')
		if err != nil {
			log.Printf("[CONNECT] read header line err: %v", err)
			return
		}
		if line == "\r\n" || line == "\n" {
			break
		}
	}

	_, err := client.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n"))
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
	defer stream.Close()

	writeAddrHeader(stream, targetAddr)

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

// handleHTTPProxy 处理普通 HTTP 代理请求
func handleHTTPProxy(client net.Conn, br *bufio.Reader, handler *ProxyHandler, parts []string) {
	method := parts[0]
	rawURL := parts[1]
	proto := parts[2]

	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" || u.Scheme != "http" {
		log.Printf("[HTTP] invalid proxy url: %q", rawURL)
		_, _ = client.Write([]byte("HTTP/1.1 400 Bad Request\r\nConnection: close\r\n\r\n"))
		return
	}

	targetAddr := u.Host
	if !strings.Contains(targetAddr, ":") {
		targetAddr += ":80"
	}
	log.Printf("[HTTP] targetAddr=%s method=%s rawURL=%s", targetAddr, method, rawURL)

	// 读取 header
	var headers []string
	hasHost := false
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			log.Printf("[HTTP] read header line err: %v", err)
			return
		}
		if line == "\r\n" || line == "\n" {
			break
		}
		headers = append(headers, line)
		if strings.HasPrefix(strings.ToLower(line), "host:") {
			hasHost = true
		}
	}

	// 改写请求行：绝对 URL -> 相对路径
	path := u.RequestURI()
	newReqLine := fmt.Sprintf("%s %s %s\r\n", method, path, proto)

	// 组装转发头
	var reqBuf strings.Builder
	reqBuf.WriteString(newReqLine)
	for _, h := range headers {
		reqBuf.WriteString(h)
	}
	if !hasHost {
		reqBuf.WriteString("Host: " + u.Host + "\r\n")
	}
	reqBuf.WriteString("\r\n")

	ctx := context.Background()
	stream, err := handler.GetProxyStream(ctx, targetAddr)
	if err != nil {
		log.Printf("[HTTP] GetProxyStream error: %v", err)
		_, _ = client.Write([]byte("HTTP/1.1 502 Bad Gateway\r\nConnection: close\r\n\r\n"))
		return
	}
	defer stream.Close()

	writeAddrHeader(stream, targetAddr)

	if _, err := stream.Write([]byte(reqBuf.String())); err != nil {
		log.Printf("[HTTP] write request header err: %v", err)
		return
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(stream, br) // 转发 body
	}()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(client, stream) // 回写响应
	}()
	wg.Wait()
	log.Println("[HTTP] proxy exit")
}

func writeAddrHeader(stream io.Writer, targetAddr string) error {
	addrBytes := []byte(targetAddr)
	var lenBuf [2]byte
	binary.BigEndian.PutUint16(lenBuf[:], uint16(len(addrBytes)))

	if _, err := stream.Write(lenBuf[:]); err != nil {
		log.Printf("[HTTP] write len header err: %v", err)
		return err
	}
	if _, err := stream.Write(addrBytes); err != nil {
		log.Printf("[HTTP] write addr header err: %v", err)
		return err
	}
	return nil
}
