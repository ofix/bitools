package discovery

// TunnelAnnounce 服务广播报文
type TunnelAnnounce struct {
	HTTP2Addr      string `json:"h2"`
	SSH2Addr       string `json:"ssh"`
	QUICAddr       string `json:"quic"`
	CertServerAddr string `json:"cert_srv"`
	Version        string `json:"ver"`
}
