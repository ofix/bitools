package main

import (
	"time"
)

type TimerItem struct {
	WakeAt time.Time
	Sess   *Session
}

type TimerHeap []TimerItem

func (h TimerHeap) Len() int           { return len(h) }
func (h TimerHeap) Less(i, j int) bool { return h[i].WakeAt.Before(h[j].WakeAt) }
func (h TimerHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }

func (h *TimerHeap) Push(x interface{}) {
	*h = append(*h, x.(TimerItem))
}

func (h *TimerHeap) Pop() interface{} {
	old := *h
	n := len(old)
	item := old[n-1]
	*h = old[:n-1]
	return item
}
