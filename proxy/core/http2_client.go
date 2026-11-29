package core

import (
	"context"
	"crypto/tls"
	"io"
	"net/http"
	"golang.org/x/net/http2"
)

type HTTP2Transport struct {
	client *http.Client
	addr   string
}

func NewHTTP2Transport(addr string) (*HTTP2Transport, error) {
	tlsConf := &tls.Config{InsecureSkipVerify: true}
	tr := &http.Transport{
		TLSClientConfig: tlsConf,
	}
	_ = http2.ConfigureTransport(tr)
	return &HTTP2Transport{
		client: &http.Client{Transport: tr},
		addr:   addr,
	}, nil
}

// http2Stream 拆分读、写两个方向
type http2Stream struct {
	r io.ReadCloser       // 下行：response body
	w io.WriteCloser      // 上行：request body
}

func (s *http2Stream) Read(b []byte) (int, error) {
	return s.r.Read(b)
}
func (s *http2Stream) Write(b []byte) (int, error) {
	return s.w.Write(b)
}
func (s *http2Stream) Close() error {
	_ = s.w.Close()
	_ = s.r.Close()
	return nil
}

func (h *HTTP2Transport) OpenStream(ctx context.Context) (Stream, error) {
	pr, pw := io.Pipe() // Pipe：客户端往pw写，作为request body
	req, err := http.NewRequestWithContext(ctx, "POST", "https://"+h.addr+"/tunnel", pr)
	if err != nil {
		return nil, err
	}
	rc, err := h.client.Do(req)
	if err != nil {
		_ = pw.Close()
		return nil, err
	}
	return &http2Stream{
		r: rc.Body,
		w: pw,
	}, nil
}

func (h *HTTP2Transport) AcceptStream(ctx context.Context) (Stream, error) {
	return nil, nil
}
func (h *HTTP2Transport) Close() error { return nil }
