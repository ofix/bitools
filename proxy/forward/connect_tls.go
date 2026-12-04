package forward

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"net"
	"proxy/core"
	"strings"
	"sync"
)

// ServeConnectTLS 仅在外部传入证书时可用，无证书直接报错
func ServeConnectTLS(handler *ProxyHandler, certBundle *core.ProxyCertBundle) (int, error) {
	if certBundle == nil {
		return 0, fmt.Errorf("connect-tls requires certificate from discovery server, no cert provided")
	}

	// 从 PEM 解析证书密钥对
	certPair, err := tls.X509KeyPair(certBundle.CertPem, certBundle.KeyPem)
	if err != nil {
		return 0, fmt.Errorf("load x509 key pair: %w", err)
	}

	tlsConf := &tls.Config{
		Certificates: []tls.Certificate{certPair},
		MinVersion:   tls.VersionTLS12,
		ClientAuth:   tls.NoClientCert,
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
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
	return port, nil
}

func handleConnectTLS(client net.Conn, handler *ProxyHandler) {
	log.Println("[TLS-CONNECT] new client incoming")
	defer func() {
		log.Println("[TLS-CONNECT] client close")
		_ = client.Close()
	}()

	br := bufio.NewReader(client)
	reqLine, err := br.ReadString('\n')
	log.Printf("[TLS-CONNECT] ReadString reqLine=%q, err=%v", err)
	if err != nil {
		log.Printf("[TLS-CONNECT] read request line failed: %v", err)
		return
	}

	parts := strings.Fields(reqLine)
	if len(parts) != 3 || strings.ToUpper(parts[0]) != "CONNECT" {
		log.Printf("[TLS-CONNECT] invalid method, req: %q", reqLine)
		return
	}
	targetAddr := parts[1]
	log.Printf("[TLS-CONNECT] targetAddr=%s", targetAddr)

	for {
		line, err := br.ReadString('\n')
		if err != nil {
			log.Printf("[TLS-CONNECT] read header line err: %v", err)
			return
		}
		log.Printf("[TLS-CONNECT] header line: %q", line)
		if line == "\r\n" || line == "\n" {
			log.Println("[TLS-CONNECT] header end")
			break
		}
	}

	_, err = client.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n"))
	if err != nil {
		log.Printf("[TLS-CONNECT] write 200 resp err: %v", err)
		return
	}
	log.Println("[TLS-CONNECT] replied 200 ok")

	ctx := context.Background()
	stream, err := handler.GetProxyStream(ctx)
	if err != nil {
		log.Printf("[TLS-CONNECT] GetProxyStream error: %v", err)
		return
	}
	log.Println("[TLS-CONNECT] get tunnel stream success")
	defer stream.Close()

	addrBytes := []byte(targetAddr)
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
	log.Println("[TLS-CONNECT] binary header write done, start copy")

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
	log.Println("[TLS-CONNECT] tunnel exit")
}
