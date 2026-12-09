package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

var httpClient *HttpClient

type CapResult struct {
	OK         bool
	Data       map[string]any
	StatusCode int
	Message    string
}

func CallCap(ctx context.Context, stepName string, host string, vars map[string]any, step *Step) (CapResult, error) {
	headers, err := BuildHeadersFromVars(step.Headers, vars)
	if err != nil {
		return CapResult{OK: false, Message: "parse headers failed"}, err
	}
	url := strings.ReplaceAll(step.URL, "{{host}}", host)

	var bundle RespBundle
	switch step.Action {
	case "login", "request":
		var body map[string]any
		if step.Body != "" {
			if err := json.Unmarshal([]byte(step.Body), &body); err != nil {
				return CapResult{OK: false, Message: "body json invalid"}, err
			}
		}
		resp, err := httpClient.Request(ctx, step.Method, url, headers, body)
		if err != nil {
			return CapResult{OK: false, Message: "http request fail"}, err
		}
		bundle, err = ReadRespBundle(resp)
		if err != nil {
			return CapResult{OK: false, StatusCode: bundle.StatusCode, Message: "parse response fail"}, err
		}

	case "upload":
		var formData map[string]string
		if step.FormData != "" {
			if err := json.Unmarshal([]byte(step.FormData), &formData); err != nil {
				return CapResult{OK: false, Message: "form_data json invalid"}, err
			}
		}
		resp, err := httpClient.Upload(ctx, url, headers, step.File, step.FormField, formData)
		if err != nil {
			return CapResult{OK: false, Message: "upload fail"}, err
		}
		bundle, err = ReadRespBundle(resp)
		if err != nil {
			return CapResult{OK: false, StatusCode: bundle.StatusCode, Message: "parse upload response fail"}, err
		}

	default:
		return CapResult{OK: false, Message: "unknown action " + step.Action}, nil
	}

	// 状态码校验
	if step.StatusCode != 0 && bundle.StatusCode != step.StatusCode {
		return CapResult{
			OK:         false,
			StatusCode: bundle.StatusCode,
			Data:       bundle.Body,
			Message:    fmt.Sprintf("expect status %d, got %d", step.StatusCode, bundle.StatusCode),
		}, nil
	}

	return CapResult{
		OK:         true,
		StatusCode: bundle.StatusCode,
		Data:       bundle.Body,
	}, nil
}
