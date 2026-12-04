package core

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

type ProxyCertBundle struct {
	CertPem []byte
	KeyPem  []byte
	RootCA  []byte
}

func FetchProxyCerts(endpoint string) (*ProxyCertBundle, error) {
	path, err := EncryptURL("tls_certs")
	if err != nil {
		return nil, err
	}
	url := fmt.Sprintf("http://%s/%s", endpoint, path)

	resp, err := http.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("http status: %s", resp.Status)
	}

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var wrap struct {
		Data string `json:"_"`
	}
	if err := json.Unmarshal(raw, &wrap); err != nil {
		return nil, fmt.Errorf("unmarshal outer wrap: %w", err)
	}

	// 只在这里一次 base64：还原 EncryptData 的包
	packet, err := base64.StdEncoding.DecodeString(wrap.Data)
	if err != nil {
		return nil, fmt.Errorf("decode base64 packet: %w", err)
	}

	plainJSON, ok := DecryptData(packet)
	if !ok {
		return nil, fmt.Errorf("DecryptData failed")
	}

	var data struct {
		Cert string `json:"cert"`
		Key  string `json:"key"`
		CA   string `json:"ca"`
	}
	if err := json.Unmarshal(plainJSON, &data); err != nil {
		return nil, fmt.Errorf("unmarshal inner cert bundle: %w", err)
	}

	// 重点：服务端是把 []byte 直接转 string，不是 base64
	return &ProxyCertBundle{
		CertPem: []byte(data.Cert),
		KeyPem:  []byte(data.Key),
		RootCA:  []byte(data.CA),
	}, nil
}
