package core

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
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
	bundle := &ProxyCertBundle{
		CertPem: []byte(data.Cert),
		KeyPem:  []byte(data.Key),
		RootCA:  []byte(data.CA),
	}

	// 获取 exe 所在目录作为证书保存路径
	certDir, err := getExeDir()
	if err != nil {
		return nil, err
	}

	if err := saveCertBundle(certDir, bundle); err != nil {
		return nil, fmt.Errorf("save cert bundle: %w", err)
	}

	return bundle, nil
}

// getExeDir 返回 httpd.exe（或 httpd 二进制）所在的目录绝对路径
func getExeDir() (string, error) {
	// 获取可执行文件路径（可能包含符号链接）
	exePath, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("get executable path: %w", err)
	}

	// 解析符号链接，拿到真实路径
	// Windows 快捷方式 / Linux 软链接场景下，os.Executable 可能返回链接路径
	realPath, err := filepath.EvalSymlinks(exePath)
	if err != nil {
		// 解析失败时降级使用原始路径，不阻断流程
		realPath = exePath
	}

	// 取目录部分
	dir := filepath.Dir(realPath)
	return dir, nil
}

// 将证书、私钥、CA 写入 certDir 目录
// 文件名固定为 httpd.cert.pem / httpd.key.pem / ca.pem
func saveCertBundle(dir string, b *ProxyCertBundle) error {
	// 目录不存在则创建（跨平台安全，MkdirAll 内部处理路径分隔符）
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("mkdir %s: %w", dir, err)
	}

	// 逐个写入；私钥权限 0600，证书 0644
	files := []struct {
		name string
		data []byte
		perm os.FileMode
	}{
		{"httpd.cert.pem", b.CertPem, 0644},
		{"httpd.key.pem", b.KeyPem, 0600},
		// {"httpd.ca.crt", b.RootCA, 0644},
	}

	for _, f := range files {
		// 规范化换行符：PEM 标准要求 LF，防止服务端/中间层引入 CRLF
		content := normalizePEMLineEndings(f.data)
		// filepath.Join 自动使用当前平台的分隔符，不要手拼 "/" 或 "\"
		path := filepath.Join(dir, f.name)
		if err := os.WriteFile(path, content, f.perm); err != nil {
			return fmt.Errorf("write %s: %w", path, err)
		}
	}
	return nil
}

// normalizePEMLineEndings 把 CRLF 统一成 LF
// Windows 上生成的 PEM 如果经过文本模式处理可能带 \r\n，
// 部分 OpenSSL 版本和严格校验的客户端会因此解析失败
func normalizePEMLineEndings(pemData []byte) []byte {
	pemData = bytes.ReplaceAll(pemData, []byte("\r\n"), []byte("\n"))
	pemData = bytes.ReplaceAll(pemData, []byte("\r"), []byte("\n"))
	return pemData
}
