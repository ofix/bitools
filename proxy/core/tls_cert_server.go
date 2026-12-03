package core

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net/http"
	"proxy/core/discovery"
	"sync"
)

// CertBundle 缓存证书、CRL、CA 根证书
type CertBundle struct {
	TLSCert    tls.Certificate
	CRLDer     []byte
	ServerCert []byte
	RootCA     []byte
}

// TlsCertServer 证书 & CRL 分发服务
type TlsCertServer struct {
	mu     sync.RWMutex
	bundle *CertBundle
	srv    *http.Server
}

// NewTlsCertServer 创建实例
func NewTlsCertServer() *TlsCertServer {
	return &TlsCertServer{}
}

// Start 启动，addr 例如 ":20000"
func (s *TlsCertServer) Start(addr string) error {
	// 生成 crl 的混淆后缀，证书 CRL 分发点使用
	crlObfPath, err := EncryptURL("crl")
	if err != nil {
		return fmt.Errorf("encode crl path: %w", err)
	}

	ipList, err := discovery.GetLocalIPList()
	if err != nil {
		return fmt.Errorf("get local ip list: %w", err)
	}

	// 全部拼带混淆后缀的 CRL 地址，写入证书
	var crlURLs []string
	for _, ip := range ipList {
		crlURLs = append(crlURLs, fmt.Sprintf("http://%s%s/%s", ip.String(), addr, crlObfPath))
	}

	// 生成证书链
	tlsCert, crlDer, caPem, serverPem, err := GenProxyServerLocalTLSCert(crlURLs)
	if err != nil {
		return fmt.Errorf("gen proxy tls cert: %w", err)
	}

	s.mu.Lock()
	s.bundle = &CertBundle{
		TLSCert:    tlsCert,
		CRLDer:     crlDer,
		ServerCert: serverPem,
		RootCA:     caPem,
	}
	s.mu.Unlock()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{obf}", func(w http.ResponseWriter, r *http.Request) {
		obf := r.PathValue("obf")
		resKey, ok := DecryptURL(obf)
		if !ok {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}

		s.mu.RLock()
		b := s.bundle
		s.mu.RUnlock()
		if b == nil {
			http.Error(w, "resource not ready", http.StatusServiceUnavailable)
			return
		}

		switch resKey {
		case "crl":
			w.Header().Set("Content-Type", "application/pkix-crl")
			_, _ = w.Write(b.CRLDer)
		case "server_cert":
			w.Header().Set("Content-Type", "application/x-pem-file")
			_, _ = w.Write(b.ServerCert)
		case "ca":
			w.Header().Set("Content-Type", "application/x-pem-file")
			_, _ = w.Write(b.RootCA)
		default:
			http.Error(w, "unknown resource", http.StatusNotFound)
		}
	})

	s.srv = &http.Server{
		Addr:    addr,
		Handler: mux,
	}

	go func() {
		err := s.srv.ListenAndServe()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			fmt.Printf("TlsCertServer listen error: %v\n", err)
		}
	}()
	return nil
}

// Stop 停止服务
func (s *TlsCertServer) Stop() error {
	if s.srv == nil {
		return nil
	}
	return s.srv.Close()
}
