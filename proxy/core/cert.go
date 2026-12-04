package core

import (
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"math/big"
	"net"
	"os"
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
const (
	caCertFile     = "httpd.ca.crt"
	caKeyFile      = "httpd.ca.key"
	serverCertFile = "httpd.cert.pem"
	serverKeyFile  = "httpd.key.pem"
)

var oidSubjectKeyID = asn1.ObjectIdentifier{2, 5, 29, 14}

// 明确接收 *rsa.PublicKey，避免值类型传入导致 MarshalPKIXPublicKey / CRL 签名失败
func calcSubjectKeyID(pub *rsa.PublicKey) ([]byte, error) {
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return nil, err
	}
	sum := sha1.Sum(der)
	return sum[:], nil
}

func GenProxyServerLocalTLSCert(crlURLs []string) (tlsCert tls.Certificate, crl []byte, caPem []byte, serverPem []byte, serverPrivPem []byte, err error) {
	// CA 用 RSA，解决老 Go CRL 不支持 ECDSA issuer
	caPriv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return tls.Certificate{}, nil, nil, nil, nil, err
	}
	caSerialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	caSerial, err := rand.Int(rand.Reader, caSerialLimit)
	if err != nil {
		return tls.Certificate{}, nil, nil, nil, nil, err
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
		return tls.Certificate{}, nil, nil, nil, nil, err
	}

	caCert, err := x509.ParseCertificate(caDer)
	if err != nil {
		return tls.Certificate{}, nil, nil, nil, nil, err
	}

	caPem = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDer})
	if err := os.WriteFile(caCertFile, caPem, 0644); err != nil {
		return tls.Certificate{}, nil, nil, nil, nil, err
	}

	caKeyDer, err := x509.MarshalPKCS8PrivateKey(caPriv)
	if err != nil {
		return tls.Certificate{}, nil, nil, nil, nil, err
	}
	caKeyPem := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: caKeyDer})
	if err := os.WriteFile(caKeyFile, caKeyPem, 0600); err != nil {
		return tls.Certificate{}, nil, nil, nil, nil, err
	}

	// 服务端证书继续用 RSA（握手性能更好，且与原逻辑保持一致）
	serverPriv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return tls.Certificate{}, nil, nil, nil, nil, err
	}
	svSerial, err := rand.Int(rand.Reader, caSerialLimit)
	if err != nil {
		return tls.Certificate{}, nil, nil, nil, nil, err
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

	serverDer, err := x509.CreateCertificate(rand.Reader, &serverTemplate, caCert, &serverPriv.PublicKey, caPriv)
	if err != nil {
		return tls.Certificate{}, nil, nil, nil, nil, err
	}

	serverPem = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: serverDer})
	if err := os.WriteFile(serverCertFile, serverPem, 0644); err != nil {
		return tls.Certificate{}, nil, nil, nil, nil, err
	}
	svKeyDer, err := x509.MarshalPKCS8PrivateKey(serverPriv)
	if err != nil {
		return tls.Certificate{}, nil, nil, nil, nil, err
	}
	serverPrivPem = pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: svKeyDer})
	if err := os.WriteFile(serverKeyFile, serverPrivPem, 0600); err != nil {
		return tls.Certificate{}, nil, nil, nil, nil, err
	}

	certPair, err := tls.X509KeyPair(serverPem, serverPrivPem)
	if err != nil {
		return tls.Certificate{}, nil, nil, nil, nil, err
	}

	crlBytes, err := generateCRL(caCert, caPriv)
	if err != nil {
		return tls.Certificate{}, nil, nil, nil, nil, err
	}

	return certPair, crlBytes, caPem, serverPem, serverPrivPem, nil
}

func generateCRL(caCert *x509.Certificate, caPriv crypto.Signer) ([]byte, error) {
	crlNumberLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	crlNumber, err := rand.Int(rand.Reader, crlNumberLimit)
	if err != nil {
		return nil, err
	}

	crlTemplate := &x509.RevocationList{
		Number:     crlNumber,
		ThisUpdate: time.Now(), // 【关键修复】必须指定当前时间
		NextUpdate: time.Now().Add(30 * 24 * time.Hour),
		// 【建议添加】显式指定 Issuer，虽然有些系统能从签名证书推断，但显式指定更稳妥
		Issuer: caCert.Subject,
	}

	crlDer, err := x509.CreateRevocationList(rand.Reader, crlTemplate, caCert, caPriv)
	if err != nil {
		return nil, err
	}
	return crlDer, nil
}
