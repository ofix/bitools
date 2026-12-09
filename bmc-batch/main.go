package main

import (
	"context"
	"fmt"
	"os"
	"time"
)

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	insecure := false
	// 简单命令行标记：./bmc-batch -insecure
	for _, arg := range os.Args {
		if arg == "-insecure" {
			insecure = true
		}
	}

	concurrency := 4
	maxSessions := 20
	httpClient = NewHttpClient(insecure)
	sched := NewScheduler(concurrency, maxSessions, ctx)

	for i := 0; i < concurrency; i++ {
		go sched.Worker(i)
	}
	go sched.TimerLoop()

	hosts, err := LoadHosts("hosts.lst")
	if err != nil {
		fmt.Println("load hosts failed:", err)
		return
	}
	flow, err := LoadFlowFile("batch.flow")
	if err != nil {
		fmt.Println("load flow failed:", err)
		return
	}

	for idx, host := range hosts {
		sess := &Session{
			ID:        fmt.Sprintf("sess-%d", idx),
			Item:      host,
			StepIndex: 0,
			Vars:      make(map[string]any),
			Flow:      flow,
			StepStart: time.Now(),
		}
		sched.Dispatch(sess)
	}

	time.Sleep(60 * time.Second)
	fmt.Println("main exit")
}
