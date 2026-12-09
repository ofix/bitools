package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
)

type HttpClient struct {
	client *http.Client
}

var globalInsecureSkipVerify bool

func NewHttpClient(insecure bool) *HttpClient {
	tr := &http.Transport{
		MaxIdleConns:        100,
		MaxIdleConnsPerHost: 10,
	}
	if insecure {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}
	globalInsecureSkipVerify = insecure
	return &HttpClient{
		client: &http.Client{Transport: tr},
	}
}

func (hc *HttpClient) Request(ctx context.Context, method, url string, headers map[string]string, body any) (*http.Response, error) {
	var reqBody io.Reader
	if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reqBody = bytes.NewBuffer(buf)
		if headers == nil {
			headers = make(map[string]string)
		}
		headers["Content-Type"] = "application/json"
	}

	req, err := http.NewRequestWithContext(ctx, method, url, reqBody)
	if err != nil {
		return nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return hc.client.Do(req)
}

func (hc *HttpClient) Upload(ctx context.Context, url string, headers map[string]string, filePath, formField string, formData map[string]string) (*http.Response, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var buf bytes.Buffer
	mp := multipart.NewWriter(&buf)

	for k, v := range formData {
		_ = mp.WriteField(k, v)
	}
	fw, err := mp.CreateFormFile(formField, filePath)
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(fw, f); err != nil {
		return nil, err
	}
	mp.Close()

	req, err := http.NewRequestWithContext(ctx, "POST", url, &buf)
	if err != nil {
		return nil, err
	}
	if headers == nil {
		headers = make(map[string]string)
	}
	headers["Content-Type"] = mp.FormDataContentType()
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return hc.client.Do(req)
}

type RespBundle struct {
	StatusCode int
	Body       map[string]any
}

func ReadRespBundle(resp *http.Response) (RespBundle, error) {
	defer resp.Body.Close()
	var out map[string]any
	err := json.NewDecoder(resp.Body).Decode(&out)
	if err != nil {
		return RespBundle{StatusCode: resp.StatusCode}, fmt.Errorf("not json: %w", err)
	}
	return RespBundle{StatusCode: resp.StatusCode, Body: out}, nil
}

func BuildHeadersFromVars(rawHeaderStr string, vars map[string]any) (map[string]string, error) {
	if rawHeaderStr == "" {
		return nil, nil
	}
	var h map[string]string
	if err := json.Unmarshal([]byte(rawHeaderStr), &h); err != nil {
		return nil, err
	}
	if token, ok := vars["token"].(string); ok && token != "" {
		h["Authorization"] = "Bearer " + token
	}
	return h, nil
}
