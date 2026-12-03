package core

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"proxy/core/discovery"
	"time"

	"golang.org/x/crypto/ssh"
)

// GenSelfSignedTLS 生成自签名TLS证书（QUIC/HTTP2用）
// GenSelfSignedTLS 生成自签名TLS证书（QUIC/HTTP2用）
func GenSelfSignedTLS() (tls.Certificate, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject: pkix.Name{
			CommonName: "tunnel-proxy",
		},
		// 删掉固定IP，改成允许任意SAN，局域网客户端InsecureSkipVerify场景更省心
		DNSNames:    []string{"tunnel-proxy.local"},
		NotBefore:   time.Now(),
		NotAfter:    time.Now().Add(100 * 365 * 24 * time.Hour),
		KeyUsage:    x509.KeyUsageDigitalSignature, // ed25519 不支持 KeyEncipherment，删掉！
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	sk := ed25519.PrivateKey(priv)
	pk := ed25519.PublicKey(pub)
	derBytes, err := x509.CreateCertificate(rand.Reader, template, template, pk, sk)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{
		Certificate: [][]byte{derBytes},
		PrivateKey:  sk,
	}, nil
}

// GenSSHHostSigner 生成SSH服务端host key signer
func GenSSHHostSigner() (ssh.Signer, error) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	sk := ed25519.PrivateKey(priv)
	signer, err := ssh.NewSignerFromKey(sk)
	if err != nil {
		return nil, err
	}
	return signer, nil
}

// //////////////  HTTPS 代理服务器证书  /////////////////
func GenProxyServerCerts() (cert tls.Certificate, crl []byte, err error) {
	ipList, err := discovery.GetLocalIPList()
	if err != nil {
		return cert, nil, fmt.Errorf("get local ip list: %w", err)
	}
	const controlPort = 20000
	var crlURLs []string
	for _, ip := range ipList {
		crlURLs = append(crlURLs, fmt.Sprintf("http://%s:%d/ctrl/crl", ip.String(), controlPort))
	}

	// 调用你之前的 GenProxyServerLocalTLSCert
	cert, crl, err = GenProxyServerLocalTLSCert(crlURLs)
	if err != nil {
		return cert, nil, fmt.Errorf("GenProxyServerLocalTLSCert: %w", err)
	}
	return cert, crl, nil
}

const (
	caCertFile     = "httpd.ca.crt"
	caKeyFile      = "httpd.ca.key"
	serverCertFile = "httpd.cert.pem"
	serverKeyFile  = "httpd.key.pem"
)

// GenProxyServerLocalTLSCert
// crlURLs：多个 CRL 分发地址，A 启动时传入当前有效的地址列表
func GenProxyServerLocalTLSCert(crlURLs []string) (tls.Certificate, []byte, error) {
	// 每次启动直接新建，不再判断文件是否存在
	// 1. 生成 CA
	caPriv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	caSerialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	caSerial, err := rand.Int(rand.Reader, caSerialLimit)
	if err != nil {
		return tls.Certificate{}, nil, err
	}

	caTemplate := x509.Certificate{
		SerialNumber: caSerial,
		Subject: pkix.Name{
			Organization: []string{"bitools-CA"},
			CommonName:   "httpd-root-ca",
		},
		NotBefore:             time.Now(),
		NotAfter:              time.Now().AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		IsCA:                  true,
		BasicConstraintsValid: true,
		CRLDistributionPoints: crlURLs,
	}
	caDer, err := x509.CreateCertificate(rand.Reader, &caTemplate, &caTemplate, &caPriv.PublicKey, caPriv)
	if err != nil {
		return tls.Certificate{}, nil, err
	}

	// 覆盖写入 CA
	caPem := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDer})
	if err := os.WriteFile(caCertFile, caPem, 0644); err != nil {
		return tls.Certificate{}, nil, err
	}
	caKeyDer, err := x509.MarshalECPrivateKey(caPriv)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	caKeyPem := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: caKeyDer})
	if err := os.WriteFile(caKeyFile, caKeyPem, 0600); err != nil {
		return tls.Certificate{}, nil, err
	}

	// 2. 签发 proxy 本地服务证书
	serverPriv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	svSerial, err := rand.Int(rand.Reader, caSerialLimit)
	if err != nil {
		return tls.Certificate{}, nil, err
	}

	serverTemplate := x509.Certificate{
		SerialNumber: svSerial,
		Subject: pkix.Name{
			Organization: []string{"httpd"},
			CommonName:   "127.0.0.1",
		},
		NotBefore:             time.Now(),
		NotAfter:              time.Now().AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IPAddresses:           []net.IP{net.IPv4(127, 0, 0, 1)},
		DNSNames:              []string{"localhost"},
		CRLDistributionPoints: crlURLs,
	}

	serverDer, err := x509.CreateCertificate(rand.Reader, &serverTemplate, &caTemplate, &serverPriv.PublicKey, caPriv)
	if err != nil {
		return tls.Certificate{}, nil, err
	}

	svPem := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: serverDer})
	if err := os.WriteFile(serverCertFile, svPem, 0644); err != nil {
		return tls.Certificate{}, nil, err
	}
	svKeyDer, err := x509.MarshalECPrivateKey(serverPriv)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	svKeyPem := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: svKeyDer})
	if err := os.WriteFile(serverKeyFile, svKeyPem, 0600); err != nil {
		return tls.Certificate{}, nil, err
	}

	certPair, err := tls.X509KeyPair(svPem, svKeyPem)
	if err != nil {
		return tls.Certificate{}, nil, err
	}

	crlBytes, err := generateCRL(&caTemplate, caPriv)
	return certPair, crlBytes, nil
}

// generateCRL 生成空吊销列表
func generateCRL(caCert *x509.Certificate, caPriv crypto.Signer) ([]byte, error) {
	crlTemplate := &x509.RevocationList{
		NextUpdate: time.Now().Add(30 * 24 * time.Hour),
	}
	crlDer, err := x509.CreateRevocationList(rand.Reader, crlTemplate, caCert, caPriv)
	if err != nil {
		return nil, err
	}
	return crlDer, nil
}
