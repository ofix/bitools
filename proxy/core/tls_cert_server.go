package core

import (
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"proxy/core/discovery"
	"sync"
)

// CertBundle 缓存证书、CRL、CA 根证书 + 私钥
type CertBundle struct {
	TLSCert    tls.Certificate
	CRLDer     []byte
	ServerCert []byte
	ServerKey  []byte // 新增：私钥 PEM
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
	crlObfPath, err := EncryptURL("crl")
	if err != nil {
		return fmt.Errorf("encode crl path: %w", err)
	}

	ipList, err := discovery.GetLocalIPList()
	if err != nil {
		return fmt.Errorf("get local ip list: %w", err)
	}

	var crlURLs []string
	for _, ip := range ipList {
		crlURLs = append(crlURLs, fmt.Sprintf("http://%s%s/%s", ip.String(), addr, crlObfPath))
		fmt.Printf("[proxy.server] crl server: %s\n", fmt.Sprintf("http://%s%s/%s", ip.String(), addr, crlObfPath))
	}

	// GenProxyServerLocalTLSCert 修改：返回 serverKeyPem []byte
	tlsCert, crlDer, caPem, serverPem, serverKeyPem, err := GenProxyServerLocalTLSCert(crlURLs)
	if err != nil {
		return fmt.Errorf("gen proxy tls cert: %w", err)
	}

	s.mu.Lock()
	s.bundle = &CertBundle{
		TLSCert:    tlsCert,
		CRLDer:     crlDer,
		ServerCert: serverPem,
		ServerKey:  serverKeyPem,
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

		case "tls_certs":
			// 先组装明文 json 内容（这里 cert/key/ca 直接 base64，不套 EncryptURL）
			plainObj := map[string]string{
				"cert": string(b.ServerCert),
				"key":  string(b.ServerKey),
				"ca":   string(b.RootCA),
			}

			// 序列化为明文 json
			plainJSON, err := json.Marshal(plainObj)
			if err != nil {
				http.Error(w, "json marshal failed", http.StatusInternalServerError)
				return
			}

			// 整体混淆打包
			encPacket, err := EncryptData(plainJSON)
			if err != nil {
				http.Error(w, "encrypt data failed", http.StatusInternalServerError)
				return
			}

			// 包进外层 json，只放一个字段
			out := map[string]string{
				"_": base64.StdEncoding.EncodeToString(encPacket),
			}

			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(out)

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
