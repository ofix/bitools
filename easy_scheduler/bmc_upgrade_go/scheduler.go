package bmc_upgrade_go

import (
	"sync"
	"time"
)

// Scheduler 是设备调度器：定期扫描到期设备，投递任务到协程池。
type Scheduler struct {
	mu      sync.RWMutex
	devices map[string]*Device
	pool    *TaskPool
	builder Builder
	client  *Client
	tick    time.Duration
}

// NewScheduler 创建调度器。
// workers: 协程池并发数；queueSize: 队列大小；tick: 扫描间隔。
func NewScheduler(workers, queueSize int, tick time.Duration, b Builder, client *Client) *Scheduler {
	return &Scheduler{
		devices: make(map[string]*Device),
		pool:    New(workers, queueSize, 3*time.Second),
		builder: b,
		client:  client,
		tick:    tick,
	}
}

// AddDevice 注册一台设备，初始状态为 PENDING_LOGIN。
func (scheduler *Scheduler) AddDevice(id, addr string) {
	scheduler.mu.Lock()
	defer scheduler.mu.Unlock()
	scheduler.devices[id] = &Device{
		ID:        id,
		Addr:      addr,
		State:     StatePendingLogin,
		NextRunAt: time.Now(),
	}
}

// Run 启动调度循环，阻塞直到 Stop。
// 使用方式：go mgr.Run() 在后台运行，主线程负责渲染进度。
func (scheduler *Scheduler) Run(stop <-chan struct{}) {
	ticker := time.NewTicker(scheduler.tick)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			scheduler.dispatch()
		case <-stop:
			scheduler.Shutdown()
			return
		}
	}
}

// dispatch 扫描所有设备，把到期的投递给协程池。
func (scheduler *Scheduler) dispatch() {
	now := time.Now()
	scheduler.mu.RLock()
	defer scheduler.mu.RUnlock()

	for _, d := range scheduler.devices {
		if !d.CanRun(now) {
			continue
		}

		task := NewTask(d, scheduler.builder)
		if task == nil {
			continue
		}

		t := &poolTask{
			execute: task.Execute,
			apply: func(result interface{}, success bool) {
				if success {
					task.OnSuccess(result)
					d.FinishTask(true, task.NextState(), task.SuccessInterval())
				} else {
					d.FinishTask(false, task.FailState(), task.RetryInterval())
				}
			},
		}

		if scheduler.pool.Submit(t) {
			d.BeginTask(now)
		}
	}
}

// Snapshot 返回当前所有设备状态的副本，供 UI 渲染。
func (scheduler *Scheduler) Snapshot() []*Device {
	scheduler.mu.RLock()
	defer scheduler.mu.RUnlock()
	out := make([]*Device, 0, len(scheduler.devices))
	for _, d := range scheduler.devices {
		cp := *d
		out = append(out, &cp)
	}
	return out
}

// Shutdown 停止调度器，关闭协程池并等待任务完成。
func (scheduler *Scheduler) Shutdown() {
	scheduler.pool.Shutdown()
}

// Submit 提交任务到协程池，返回是否成功。
func (scheduler *Scheduler) Submit(t Task) bool {
	return scheduler.pool.Submit(t)
}
