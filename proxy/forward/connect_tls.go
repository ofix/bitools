package forward

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/pem"
	"io"
	"log"
	"math/big"
	"net"
	"os"
	"strings"
	"sync"
	"time"
)

// ServeConnectTLS 启动 TLS包装的CONNECT代理（HTTPS代理）
// 返回监听端口，和ServeConnect/ServeSocks5签名保持一致
func ServeConnectTLS(handler *ProxyHandler) (int, error) {
	// 内存生成自签名证书，只绑定127.0.0.1
	cert, err := generateLocalTLSCert()
	if err != nil {
		return 0, err
	}
	tlsConf := &tls.Config{
		Certificates: []tls.Certificate{cert},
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
	log.Printf("[TLS-CONNECT] ReadString reqLine=%q, err=%v", reqLine, err)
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

	// 读取剩余header直到空行\r\n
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

	// 返回隧道建立成功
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

	// 和裸CONNECT完全一致的包头协议：2字节大端长度 + 目标地址字符串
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

// generateLocalTLSCert 固定证书版本：读取文件，不存在则生成并写入
func generateLocalTLSCert() (tls.Certificate, error) {
	caCertFile := "httpd-ca.crt"
	caKeyFile := "httpd-ca.key"
	serverCertFile := "httpd.crt"
	serverKeyFile := "httpd.key"

	// 存在就直接加载服务证书
	if _, err := os.Stat(serverCertFile); err == nil {
		return tls.LoadX509KeyPair(serverCertFile, serverKeyFile)
	}

	// ========== 1. 生成CA根证书 ==========
	caPriv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	caSerialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	caSerial, err := rand.Int(rand.Reader, caSerialLimit)
	if err != nil {
		return tls.Certificate{}, err
	}
	caTemplate := x509.Certificate{
		SerialNumber: caSerial,
		Subject: pkix.Name{
			Organization: []string{"bitools-CA"},
			CommonName:   "httpd-root-ca",
		},
		NotBefore:             time.Now(),
		NotAfter:              time.Now().AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, // CA必须带CertSign
		IsCA:                  true,
		BasicConstraintsValid: true,
	}
	caDer, err := x509.CreateCertificate(rand.Reader, &caTemplate, &caTemplate, &caPriv.PublicKey, caPriv)
	if err != nil {
		return tls.Certificate{}, err
	}
	// 保存CA
	caPem := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDer})
	if err := os.WriteFile(caCertFile, caPem, 0644); err != nil {
		return tls.Certificate{}, err
	}
	caKeyDer, err := x509.MarshalECPrivateKey(caPriv)
	if err != nil {
		return tls.Certificate{}, err
	}
	caKeyPem := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: caKeyDer})
	if err := os.WriteFile(caKeyFile, caKeyPem, 0600); err != nil {
		return tls.Certificate{}, err
	}

	// ========== 2. 用CA签发服务端证书 ==========
	serverPriv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	svSerial, err := rand.Int(rand.Reader, caSerialLimit)
	if err != nil {
		return tls.Certificate{}, err
	}
	serverTemplate := x509.Certificate{
		SerialNumber: svSerial,
		Subject: pkix.Name{
			Organization: []string{"httpd"},
			CommonName:   "127.0.0.1",
		},
		NotBefore:             time.Now(),
		NotAfter:              time.Now().AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IPAddresses:           []net.IP{net.IPv4(127, 0, 0, 1)},
		DNSNames:              []string{"localhost"},
	}
	serverDer, err := x509.CreateCertificate(rand.Reader, &serverTemplate, &caTemplate, &serverPriv.PublicKey, caPriv)
	if err != nil {
		return tls.Certificate{}, err
	}
	// 保存server证书
	svPem := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: serverDer})
	if err := os.WriteFile(serverCertFile, svPem, 0644); err != nil {
		return tls.Certificate{}, err
	}
	svKeyDer, err := x509.MarshalECPrivateKey(serverPriv)
	if err != nil {
		return tls.Certificate{}, err
	}
	svKeyPem := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: svKeyDer})
	if err := os.WriteFile(serverKeyFile, svKeyPem, 0600); err != nil {
		return tls.Certificate{}, err
	}

	return tls.Certificate{
		Certificate: [][]byte{serverDer},
		PrivateKey:  serverPriv,
	}, nil
}
