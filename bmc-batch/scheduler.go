package main

import (
	"container/heap"
	"context"
	"fmt"
	"math/rand"
	"sync"
	"time"
)

type Scheduler struct {
	workerCount int
	maxSessions int
	queues      []*Deque
	timerHeap   TimerHeap
	timerMu     sync.Mutex
	active      int
	activeMu    sync.Mutex
	ctx         context.Context
}

func NewScheduler(concurrency, maxSessions int, ctx context.Context) *Scheduler {
	s := &Scheduler{
		workerCount: concurrency,
		maxSessions: maxSessions,
		queues:      make([]*Deque, concurrency),
		ctx:         ctx,
	}
	for i := range s.queues {
		s.queues[i] = &Deque{}
	}
	heap.Init(&s.timerHeap)
	return s
}

func (s *Scheduler) markActive() bool {
	s.activeMu.Lock()
	defer s.activeMu.Unlock()
	if s.active >= s.maxSessions {
		return false
	}
	s.active++
	return true
}

func (s *Scheduler) markDone() {
	s.activeMu.Lock()
	defer s.activeMu.Unlock()
	s.active--
}

func (s *Scheduler) Dispatch(sess *Session) {
	if !s.markActive() {
		fmt.Printf("reject %s, reach maxSessions\n", sess.ID)
		return
	}
	idx := rand.Intn(s.workerCount)
	s.queues[idx].PushBack(sess)
}

func (s *Scheduler) ScheduleLater(sess *Session, wakeAt time.Time) {
	s.timerMu.Lock()
	defer s.timerMu.Unlock()
	heap.Push(&s.timerHeap, TimerItem{WakeAt: wakeAt, Sess: sess})
}

func (s *Scheduler) popOrSteal(workerID int) *Session {
	if v := s.queues[workerID].PopBack(); v != nil {
		return v
	}
	for i := 0; i < s.workerCount; i++ {
		target := rand.Intn(s.workerCount)
		if target == workerID {
			continue
		}
		if v := s.queues[target].PopFront(); v != nil {
			return v
		}
	}
	return nil
}

func (s *Scheduler) Worker(id int) {
	for {
		select {
		case <-s.ctx.Done():
			return
		default:
		}
		sess := s.popOrSteal(id)
		if sess == nil {
			time.Sleep(5 * time.Millisecond)
			continue
		}
		act, wake := RunStep(s.ctx, sess)
		switch act {
		case ActionContinue:
			s.queues[id].PushBack(sess)
		case ActionPoll, ActionRetry:
			s.ScheduleLater(sess, wake)
		case ActionDone, ActionAbort:
			s.markDone()
		}
	}
}

func (s *Scheduler) TimerLoop() {
	for {
		select {
		case <-s.ctx.Done():
			return
		default:
		}
		s.timerMu.Lock()
		if s.timerHeap.Len() == 0 {
			s.timerMu.Unlock()
			time.Sleep(10 * time.Millisecond)
			continue
		}
		top := s.timerHeap[0]
		now := time.Now()
		if top.WakeAt.After(now) {
			s.timerMu.Unlock()
			time.Sleep(top.WakeAt.Sub(now))
			continue
		}
		item := heap.Pop(&s.timerHeap).(TimerItem)
		s.timerMu.Unlock()
		s.Dispatch(item.Sess)
	}
}
