package main

import (
	"context"
	"fmt"
	"math/rand"
	"time"
)

type Session struct {
	ID          string
	Item        string
	StepIndex   int
	Vars        map[string]any
	Flow        *Flow
	Canceled    bool
	StepStart   time.Time
	RetryCount  int
	Stats       SessionStats
}

type SessionStats struct {
	StepOK   int
	StepFail int
	PollCnt  int
}

type StepAction string

const (
	ActionContinue StepAction = "continue"
	ActionPoll     StepAction = "poll"
	ActionRetry    StepAction = "retry"
	ActionDone     StepAction = "done"
	ActionAbort    StepAction = "abort"
)

func Jitter(d time.Duration) time.Duration {
	if d <= 0 {
		return d
	}
	scale := 0.8 + rand.Float64()*0.4
	return time.Duration(float64(d) * scale)
}

func RunStep(ctx context.Context, sess *Session) (StepAction, time.Time) {
	if sess.Canceled || ctx.Err() != nil {
		return ActionAbort, time.Time{}
	}
	step := sess.Flow.Steps[sess.StepIndex]
	now := time.Now()

	if step.Timeout > 0 && now.Sub(sess.StepStart) > step.Timeout {
		fmt.Printf("[%s] step %q timeout\n", sess.ID, step.Name)
		sess.Stats.StepFail++
		return ActionAbort, time.Time{}
	}

	res, err := CallCap(ctx, step.Name, sess.Item, sess.Vars, step)
	if err != nil || !res.OK {
		sess.RetryCount++
		if sess.RetryCount > step.RetryMax {
			fmt.Printf("[%s] step %q retry exhausted, msg=%s\n", sess.ID, step.Name, res.Message)
			sess.Stats.StepFail++
			return ActionAbort, time.Time{}
		}
		delay := Jitter(step.RetryDelay)
		fmt.Printf("[%s] step %q fail, retry %d, delay %v, msg=%s\n", sess.ID, step.Name, sess.RetryCount, delay, res.Message)
		return ActionRetry, now.Add(delay)
	}

	sess.RetryCount = 0
	ApplyExport(step.Export, sess.Vars, res.Data)

	ok, errAssert := EvaluateAssert(step.Assert, res.StatusCode, res.Data)
	if errAssert != nil {
		fmt.Printf("[%s] step %q assert compile error: %v\n", sess.ID, step.Name, errAssert)
		sess.Stats.StepFail++
		return ActionAbort, time.Time{}
	}
	if !ok {
		if step.Poll <= 0 {
			fmt.Printf("[%s] step %q assert false, no poll, abort\n", sess.ID, step.Name)
			sess.Stats.StepFail++
			return ActionAbort, time.Time{}
		}
		sess.Stats.PollCnt++
		delay := Jitter(step.Poll)
		fmt.Printf("[%s] step %q assert false, poll after %v\n", sess.ID, step.Name, delay)
		return ActionPoll, now.Add(delay)
	}

	sess.Stats.StepOK++
	sess.StepIndex++
	if sess.StepIndex >= len(sess.Flow.Steps) {
		fmt.Printf("[%s] flow done, stats=%+v\n", sess.ID, sess.Stats)
		return ActionDone, time.Time{}
	}
	sess.StepStart = now
	return ActionContinue, time.Time{}
}
