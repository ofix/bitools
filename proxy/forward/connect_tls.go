package forward

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"proxy/core"
	"strings"
	"sync"
	"time"
)

// ServeConnectTLS 仅在外部传入证书时可用，无证书直接报错
// 修改：多出返回 net.Listener
func ServeConnectTLS(handler *ProxyHandler, certBundle *core.ProxyCertBundle, portArg int) (int, net.Listener, error) {
	if certBundle == nil {
		return 0, nil, fmt.Errorf("connect-tls requires certificate from discovery server, no cert provided")
	}

	// 从 PEM 解析证书密钥对
	certPair, err := tls.X509KeyPair(certBundle.CertPem, certBundle.KeyPem)
	if err != nil {
		return 0, nil, fmt.Errorf("load x509 key pair: %w", err)
	}

	tlsConf := &tls.Config{
		Certificates: []tls.Certificate{certPair},
		MinVersion:   tls.VersionTLS12,
		ClientAuth:   tls.NoClientCert,
	}

	addr := fmt.Sprintf("127.0.0.1:%d", portArg)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return 0, nil, err
	}
	actualPort := ln.Addr().(*net.TCPAddr).Port
	tlsLn := tls.NewListener(ln, tlsConf)

	go func() {
		for {
			conn, err := tlsLn.Accept()
			if err != nil {
				log.Printf("[TLS-CONNECT] accept loop exit: %v", err)
				return
			}
			go handleConnectTLS(conn, handler)
		}
	}()
	fmt.Printf("HTTPS_LISTEN_PORT=%d\n", actualPort)
	return actualPort, ln, nil
}

func handleConnectTLS(client net.Conn, handler *ProxyHandler) {
	// 整体超时保护，避免半开连接无限期挂住
	client.SetDeadline(time.Now().Add(5 * time.Minute))
	defer func() {
		log.Println("[TLS-CONNECT] client close")
		_ = client.Close()
	}()

	br := bufio.NewReader(client)

	reqLine, err := br.ReadString('\n')
	if err != nil {
		log.Printf("[TLS-CONNECT] read request line failed: %v", err)
		return
	}
	log.Printf("[TLS-CONNECT] request line: %q", reqLine)

	parts := strings.Fields(reqLine)
	if len(parts) != 3 || strings.ToUpper(parts[0]) != "CONNECT" {
		log.Printf("[TLS-CONNECT] invalid method, req: %q", reqLine)
		return
	}
	targetAddr := parts[1]

	// 读取并丢弃请求头，同时限制总长度，防止恶意超长头部
	const maxHeaderSize = 1 << 16 // 64KB
	headerSize := 0
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			log.Printf("[TLS-CONNECT] read header line err: %v", err)
			return
		}
		headerSize += len(line)
		if headerSize > maxHeaderSize {
			log.Println("[TLS-CONNECT] header too large")
			return
		}
		if line == "\r\n" || line == "\n" {
			break
		}
	}

	// 先建立上游通道，成功后再回 200
	ctx := context.Background()
	stream, err := handler.GetProxyStream(ctx, targetAddr)
	if err != nil {
		log.Printf("[TLS-CONNECT] GetProxyStream error: %v", err)
		_, _ = client.Write([]byte("HTTP/1.1 502 Bad Gateway\r\n\r\n"))
		return
	}
	defer stream.Close()

	if _, err := client.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n")); err != nil {
		log.Printf("[TLS-CONNECT] write 200 resp err: %v", err)
		return
	}
	log.Println("[TLS-CONNECT] replied 200 ok")

	// 向上游发送目标地址（2字节大端长度 + 地址）
	addrBytes := []byte(targetAddr)
	if len(addrBytes) > math.MaxUint16 {
		log.Println("[TLS-CONNECT] target address too long")
		return
	}
	var lenBuf [2]byte
	binary.BigEndian.PutUint16(lenBuf[:], uint16(len(addrBytes)))
	if _, err := stream.Write(lenBuf[:]); err != nil {
		log.Printf("[TLS-CONNECT] write len header err: %v", err)
		return
	}
	if _, err := stream.Write(addrBytes); err != nil {
		log.Printf("[TLS-CONNECT] write addr header err: %v", err)
		return
	}

	// 双向转发：任一端结束即关闭两端，避免 goroutine 泄漏
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, err := io.Copy(stream, br)
		if err != nil {
			log.Printf("[TLS-CONNECT] client->stream copy err: %v", err)
		}
		stream.Close() // 通知另一方向退出
	}()
	go func() {
		defer wg.Done()
		_, err := io.Copy(client, stream)
		if err != nil {
			log.Printf("[TLS-CONNECT] stream->client copy err: %v", err)
		}
		client.Close() // 通知另一方向退出
	}()
	wg.Wait()
	log.Println("[TLS-CONNECT] tunnel exit")
}
