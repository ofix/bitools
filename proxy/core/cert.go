package core

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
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
