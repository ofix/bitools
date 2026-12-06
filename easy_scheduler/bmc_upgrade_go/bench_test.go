package bmc_upgrade_go

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// 测试用 BMC 实现，指向 mock server
type BenchBMC struct {
	client *Client
}

func (b *BenchBMC) Login(ctx context.Context, d *Device) (*Session, error) {
	body, err := b.client.Do(ctx, Request{
		Method: "POST",
		URL:    d.Addr + "/login",
	})
	if err != nil {
		return nil, err
	}
	_ = body
	return &Session{Token: "mock"}, nil
}

func (b *BenchBMC) Upload(ctx context.Context, d *Device) error {
	_, err := b.client.Do(ctx, Request{
		Method:  "POST",
		URL:     d.Addr + "/upload",
		Headers: map[string]string{"Authorization": d.Session.Token},
	})
	return err
}

func (b *BenchBMC) Trigger(ctx context.Context, d *Device) error {
	_, err := b.client.Do(ctx, Request{
		Method:  "POST",
		URL:     d.Addr + "/trigger",
		Headers: map[string]string{"Authorization": d.Session.Token},
	})
	return err
}

func (b *BenchBMC) Query(ctx context.Context, d *Device) (int, error) {
	_, err := b.client.Do(ctx, Request{
		Method:  "GET",
		URL:     d.Addr + "/progress",
		Headers: map[string]string{"Authorization": d.Session.Token},
	})
	if err != nil {
		return 0, err
	}
	return d.Progress + 10, nil // 简化，实际应解析响应
}

func (b *BenchBMC) Switch(ctx context.Context, d *Device) error {
	_, err := b.client.Do(ctx, Request{
		Method:  "POST",
		URL:     d.Addr + "/switch",
		Headers: map[string]string{"Authorization": d.Session.Token},
	})
	return err
}

// BenchmarkUpgrade 压测完整升级流程
func BenchmarkUpgrade(b *testing.B) {
	const (
		numDevices = 1000
		workers    = 50
		tick       = 200 * time.Millisecond
	)

	client := NewClient(3*time.Second, true)
	bmc := &BenchBMC{client: client}
	mgr := NewScheduler(workers, 200, tick, bmc, client)

	// 注册设备，全部指向同一个 mock server
	for i := 0; i < numDevices; i++ {
		mgr.AddDevice(fmt.Sprintf("bmc-%03d", i), "http://127.0.0.1:8080")
	}

	stop := make(chan struct{})
	go mgr.Run(stop)

	start := time.Now()

	// 等待所有设备完成或超时
	timeout := time.After(60 * time.Second)
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-timeout:
			b.Fatalf("timeout waiting for devices")
		case <-ticker.C:
			done := 0
			failed := 0
			for _, d := range mgr.Snapshot() {
				if d.State == StateDone {
					done++
				}
				if d.State == StateFailed || d.State == StateUnreachable {
					failed++
				}
			}
			if done+failed >= numDevices {
				elapsed := time.Since(start)
				b.Logf("Completed: %d, Failed: %d, Elapsed: %v", done, failed, elapsed)
				close(stop)
				return
			}
		}
	}
}
