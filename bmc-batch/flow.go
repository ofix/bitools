package main

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Step struct {
	Name      string
	Action    string
	URL       string
	Method    string
	Headers   string
	Body      string
	File      string
	FormField string
	FormData  string

	Poll       time.Duration
	Timeout    time.Duration
	RetryMax   int
	RetryDelay time.Duration
	StatusCode int    // 期望状态码，0=不校验
	Assert     string // 简易表达式，例如：data.ok==true, statusCode==200
	Export     string
}

type Flow struct {
	Steps []*Step
}

func LoadFlowFile(path string) (*Flow, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var steps []*Step
	var current *Step

	scanner := bufio.NewScanner(f)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		raw := strings.TrimSpace(scanner.Text())
		if raw == "" || strings.HasPrefix(raw, "#") {
			continue
		}
		if strings.HasPrefix(raw, "step ") {
			name := strings.TrimPrefix(raw, "step ")
			current = &Step{Name: name}
			steps = append(steps, current)
			continue
		}
		if current == nil {
			return nil, fmt.Errorf("line %d: no active step", lineNo)
		}
		kv := strings.SplitN(raw, "=", 2)
		if len(kv) != 2 {
			return nil, fmt.Errorf("line %d invalid kv: %s", lineNo, raw)
		}
		k, v := strings.TrimSpace(kv[0]), strings.TrimSpace(kv[1])
		switch k {
		case "action":
			current.Action = v
		case "url":
			current.URL = v
		case "method":
			current.Method = v
		case "headers":
			current.Headers = v
		case "body":
			current.Body = v
		case "file":
			current.File = v
		case "form_field":
			current.FormField = v
		case "form_data":
			current.FormData = v
		case "status_code":
			n, _ := strconv.Atoi(v)
			current.StatusCode = n
		case "poll":
			d, err := time.ParseDuration(v)
			if err != nil {
				return nil, err
			}
			current.Poll = d
		case "timeout":
			d, err := time.ParseDuration(v)
			if err != nil {
				return nil, err
			}
			current.Timeout = d
		case "retry_max":
			n, err := strconv.Atoi(v)
			if err != nil {
				return nil, err
			}
			current.RetryMax = n
		case "retry_delay":
			d, err := time.ParseDuration(v)
			if err != nil {
				return nil, err
			}
			current.RetryDelay = d
		case "assert":
			current.Assert = v
		case "export":
			current.Export = v
		default:
			return nil, fmt.Errorf("unknown key %s", k)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return &Flow{Steps: steps}, nil
}

// EvaluateAssert 简易相等判断，仅支持 a == b
func EvaluateAssert(expr string, statusCode int, data map[string]any) (bool, error) {
	if expr == "" {
		return true, nil
	}
	parts := strings.SplitN(expr, "==", 2)
	if len(parts) != 2 {
		return false, fmt.Errorf("only simple == supported: %s", expr)
	}
	left := strings.TrimSpace(parts[0])
	right := strings.TrimSpace(parts[1])

	var lhs any
	switch left {
	case "statusCode":
		lhs = statusCode
	default:
		if strings.HasPrefix(left, "data.") {
			key := strings.TrimPrefix(left, "data.")
			lhs = data[key]
		} else {
			return false, fmt.Errorf("unsupported left: %s", left)
		}
	}

	// 右侧常量简单解析
	var rhs any
	if n, err := strconv.Atoi(right); err == nil {
		rhs = n
	} else if right == "true" {
		rhs = true
	} else if right == "false" {
		rhs = false
	} else if strings.HasPrefix(right, `"`) && strings.HasSuffix(right, `"`) {
		rhs = right[1 : len(right)-1]
	} else {
		rhs = right
	}

	return equal(lhs, rhs), nil
}

func equal(a, b any) bool {
	switch va := a.(type) {
	case int:
		switch vb := b.(type) {
		case int:
			return va == vb
		case float64:
			return float64(va) == vb
		}
	case bool:
		if vb, ok := b.(bool); ok {
			return va == vb
		}
	case string:
		if vb, ok := b.(string); ok {
			return va == vb
		}
	case float64:
		if vb, ok := b.(float64); ok {
			return va == vb
		}
	}
	return false
}

func ApplyExport(expr string, vars map[string]any, data map[string]any) {
	if expr == "" {
		return
	}
	parts := strings.SplitN(expr, "=", 2)
	if len(parts) != 2 {
		return
	}
	key := strings.TrimSpace(parts[0])
	srcPath := strings.TrimSpace(parts[1])
	if srcPath == "data.token" {
		vars[key] = data["token"]
	}
	if srcPath == "data.progress" {
		vars[key] = data["progress"]
	}
}
