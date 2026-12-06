package bmc_upgrade_go

// Package pool 提供与业务无关的通用协程池。
// 池子只负责：固定 worker 数、任务超时、结果回传，不关心任务内容。

import (
	"context"
	"sync"
	"time"
)

// TaskPool 是固定大小 worker 的协程池。
type TaskPool struct {
	taskCh  chan Task
	timeout time.Duration
	wg      sync.WaitGroup
}

// New 创建一个协程池。
// workers: 并发执行的 goroutine 数量
// queueSize: 任务队列缓冲大小，队列满时 Submit 会阻塞（调用方自行控制投递节奏）
// taskTimeout: 单个任务的执行超时
func New(workers, queueSize int, taskTimeout time.Duration) *TaskPool {
	p := &TaskPool{
		taskCh:  make(chan Task, queueSize),
		timeout: taskTimeout,
	}
	for i := 0; i < workers; i++ {
		p.wg.Add(1)
		go p.worker()
	}
	return p
}

// Submit 投递一个任务，非阻塞投递失败时返回 false。
// 使用方式：调度器每轮扫描到期设备，调用 Submit 投递，不等待返回。
func (p *TaskPool) Submit(t Task) bool {
	select {
	case p.taskCh <- t:
		return true
	default:
		return false // 队列已满，调用方可下一轮重试
	}
}

// worker 循环取任务执行，带超时控制。
func (p *TaskPool) worker() {
	defer p.wg.Done()
	for t := range p.taskCh {
		ctx, cancel := context.WithTimeout(context.Background(), p.timeout)
		val, err := t.Run(ctx)
		cancel()
		if t.Apply != nil {
			t.Apply(t.ID, val, err)
		}
	}
}

// Shutdown 关闭任务通道并等待所有 worker 退出。
func (p *TaskPool) Shutdown() {
	close(p.taskCh)
	p.wg.Wait()
}

// poolTask 是提交给协程池的内部任务包装
type poolTask struct {
	execute func() (interface{}, error)
	apply   func(result interface{}, success bool)
}
