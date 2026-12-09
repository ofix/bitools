package main

import "sync"

// Deque per-worker 本地双端队列
type Deque struct {
	mu  sync.Mutex
	buf []*Session
}

func (d *Deque) PushBack(s *Session) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.buf = append(d.buf, s)
}

func (d *Deque) PopBack() *Session {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := len(d.buf)
	if n == 0 {
		return nil
	}
	v := d.buf[n-1]
	d.buf = d.buf[:n-1]
	return v
}

func (d *Deque) PopFront() *Session {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := len(d.buf)
	if n == 0 {
		return nil
	}
	v := d.buf[0]
	d.buf = d.buf[1:]
	return v
}
