package bmc_upgrade_go

import (
	"context"
	"fmt"
	"time"
)

// BMC 业务实现：只需实现 5 个方法。
type BMC struct{}

func (b *BMC) Login(ctx context.Context, d *Device) (*Session, error) {
	// TODO: 调用 Client 发登录请求
	return &Session{Token: "xxx"}, nil
}
func (b *BMC) Upload(ctx context.Context, d *Device) error  { return nil }
func (b *BMC) Trigger(ctx context.Context, d *Device) error { return nil }
func (b *BMC) Query(ctx context.Context, d *Device) (int, error) {
	return d.Progress + 10, nil
}
func (b *BMC) Switch(ctx context.Context, d *Device) error { return nil }

func main() {
	client := NewClient(3*time.Second, true)
	mgr := NewScheduler(50, 200, 200*time.Millisecond, &BMC{}, client)

	for i := 0; i < 1000; i++ {
		mgr.AddDevice(fmt.Sprintf("bmc-%03d", i), fmt.Sprintf("https://10.0.0.%d", i+1))
	}

	stop := make(chan struct{})
	go mgr.Run(stop)

	// 简单打印进度
	for {
		time.Sleep(time.Second)
		for _, d := range mgr.Snapshot() {
			if d.State != StateDone && d.State != StateUnreachable {
				fmt.Printf("%s state=%s progress=%d%%\n", d.ID, d.State, d.Progress)
			}
		}
	}
}
