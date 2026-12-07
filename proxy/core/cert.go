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
	"fmt"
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

// 生成代理服务器所需的 TLS 证书
// 策略：CA 证书持久化（不带 CRL URL），叶子证书每次重签（带动态 CRL URL）
func GenProxyServerLocalTLSCert(crlURLs []string) (tlsCert tls.Certificate, crl []byte, caPem []byte, serverPem []byte, serverPrivPem []byte, err error) {
	// 1. 加载或生成持久化 CA
	caPriv, caCert, caDer, caPem, err := loadOrGenerateCA()
	if err != nil {
		return tls.Certificate{}, nil, nil, nil, nil, err
	}

	// 每次启动都重新生成叶子证书（使用最新的 crlURLs，包含当前动态 IP）
	// 服务端证书继续用 RSA（握手性能更好，且与原逻辑保持一致）
	serverPriv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return tls.Certificate{}, nil, nil, nil, nil, err
	}

	caSerialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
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
		NotAfter:              time.Now().AddDate(1, 0, 0), // 叶子证书有效期 1 年即可
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IPAddresses:           []net.IP{net.IPv4(127, 0, 0, 1)},
		DNSNames:              []string{"localhost"},
		CRLDistributionPoints: crlURLs, // 关键点：CRL URL 写在叶子证书里，随 IP 变化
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

	// 组装 tls.Certificate，并补全证书链 (leaf + CA)
	certPair, err := tls.X509KeyPair(serverPem, serverPrivPem)
	if err != nil {
		return tls.Certificate{}, nil, nil, nil, nil, err
	}
	certPair.Certificate = append(certPair.Certificate, caDer) // 补全链，解决 Node.js 严格校验问题

	// 生成 CRL (由持久化的 CA 私钥签名)
	crlBytes, err := generateCRL(caCert, caPriv)
	if err != nil {
		return tls.Certificate{}, nil, nil, nil, nil, err
	}

	return certPair, crlBytes, caPem, serverPem, serverPrivPem, nil
}

// 如果本地存在有效的 CA 证书和私钥，则加载；否则生成新的并持久化到磁盘
func loadOrGenerateCA() (*rsa.PrivateKey, *x509.Certificate, []byte, []byte, error) {
	// 尝试读取本地已存在的 CA 文件
	caKeyPem, err1 := os.ReadFile(caKeyFile)
	caCertPem, err2 := os.ReadFile(caCertFile)

	if err1 == nil && err2 == nil {
		// 解析私钥
		keyBlock, _ := pem.Decode(caKeyPem)
		if keyBlock != nil {
			priv, err := x509.ParsePKCS8PrivateKey(keyBlock.Bytes)
			if err == nil {
				rsaPriv, ok := priv.(*rsa.PrivateKey)
				if ok {
					// 解析证书
					certBlock, _ := pem.Decode(caCertPem)
					if certBlock != nil {
						cert, err := x509.ParseCertificate(certBlock.Bytes)
						if err == nil {
							// 成功加载现有的 CA，直接返回
							fmt.Printf("[proxy.server] Load CA Cert from file success\n")
							return rsaPriv, cert, cert.Raw, caCertPem, nil
						}
					}
				}
			}
		}
		// 如果解析失败，代码会继续往下走，重新生成新的 CA
	}

	// --- 生成新的 CA ---
	caPriv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, nil, nil, nil, err
	}

	caSerialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	caSerial, err := rand.Int(rand.Reader, caSerialLimit)
	if err != nil {
		return nil, nil, nil, nil, err
	}

	caTemplate := x509.Certificate{
		SerialNumber: caSerial,
		Subject: pkix.Name{
			Organization: []string{"bitools-CA"},
			CommonName:   "httpd-root-ca",
		},
		NotBefore:             time.Now(),
		NotAfter:              time.Now().AddDate(10, 0, 0), // CA 有效期 10 年
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		IsCA:                  true,
		BasicConstraintsValid: true,
		// 注意：CA 证书不再设置 CRLDistributionPoints，避免 IP 变化导致 CA 失效
	}

	caDer, err := x509.CreateCertificate(rand.Reader, &caTemplate, &caTemplate, &caPriv.PublicKey, caPriv)
	if err != nil {
		return nil, nil, nil, nil, err
	}

	caCert, err := x509.ParseCertificate(caDer)
	if err != nil {
		return nil, nil, nil, nil, err
	}

	// 写入证书文件
	caPem := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDer})
	if err := os.WriteFile(caCertFile, caPem, 0644); err != nil {
		return nil, nil, nil, nil, err
	}

	// 写入私钥文件
	caKeyDer, err := x509.MarshalPKCS8PrivateKey(caPriv)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	caKeyPem = pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: caKeyDer})
	if err := os.WriteFile(caKeyFile, caKeyPem, 0600); err != nil {
		return nil, nil, nil, nil, err
	}

	return caPriv, caCert, caDer, caPem, nil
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
