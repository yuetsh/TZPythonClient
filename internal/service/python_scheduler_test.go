package service

import (
	"context"
	"testing"
	"time"
)

func TestPythonSchedulerReportsQueuePositionAndCancelsWaiter(t *testing.T) {
	q := newPythonScheduler(1)
	first, ok := q.acquire(context.Background(), false, "")
	if !ok {
		t.Fatal("first acquire failed")
	}
	done := make(chan bool, 1)
	go func() {
		_, ok := q.acquire(context.Background(), true, "S001")
		done <- ok
	}()
	waitScheduler(t, func() bool { return q.status().TrialQueued == 1 })
	if state, pos := q.trialStatus("S001"); state != "queued" || pos != 1 {
		t.Fatalf("queued trial = %q %d", state, pos)
	}

	// 取消排队中的请求不应影响已开始的请求和后续请求。
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if ticket, ok := q.acquire(ctx, true, "S002"); ok || ticket != nil {
		t.Fatalf("cancelled acquire = %+v ok=%v", ticket, ok)
	}
	if st := q.status(); st.TrialQueued != 1 || st.Queued != 1 {
		t.Fatalf("queue after cancel = %+v", st)
	}

	q.release(first)
	if !<-done {
		t.Fatal("queued trial should run after release")
	}
	waitScheduler(t, func() bool { return q.status().Running == 1 })
	if state, _ := q.trialStatus("S001"); state != "running" {
		t.Fatalf("trial state = %q", state)
	}
}

func TestPythonSchedulerGivesGradingPriorityButKeepsTrialMoving(t *testing.T) {
	q := newPythonScheduler(2)
	a, _ := q.acquire(context.Background(), false, "")
	b, _ := q.acquire(context.Background(), false, "")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	trials := make(chan *pythonTicket, 2)
	go func() {
		ticket, _ := q.acquire(ctx, true, "S001")
		trials <- ticket
	}()
	waitScheduler(t, func() bool { return q.status().TrialQueued == 1 })
	go func() {
		ticket, _ := q.acquire(ctx, true, "S002")
		trials <- ticket
	}()
	waitScheduler(t, func() bool { return q.status().TrialQueued == 2 })

	gradeDone := make(chan *pythonTicket, 1)
	go func() {
		ticket, _ := q.acquire(ctx, false, "")
		gradeDone <- ticket
	}()
	waitScheduler(t, func() bool { return q.status().GradingQueued == 1 })

	// 释放一个名额：容量大于 1 且尚无试运行时，试运行先获得一个名额。
	q.release(a)
	trial := <-trials
	if trial == nil {
		t.Fatal("expected a trial to be granted")
	}
	waitScheduler(t, func() bool { return q.status().TrialRunning == 1 })
	select {
	case <-gradeDone:
		t.Fatal("grading should not start before the reserved trial slot")
	case <-time.After(30 * time.Millisecond):
	}
	if st := q.status(); st.GradingRunning != 1 || st.TrialRunning != 1 || st.TrialQueued != 1 || st.GradingQueued != 1 {
		t.Fatalf("active after first release = %+v", st)
	}

	// 再释放一个名额：已有试运行在执行，正式判题优先于仍在排队的第二个试运行。
	q.release(b)
	if grade := <-gradeDone; grade == nil {
		t.Fatal("grading should run after a slot is free")
	}
	if st := q.status(); st.TrialQueued != 1 || st.GradingQueued != 0 || st.TrialRunning != 1 || st.GradingRunning != 1 {
		t.Fatalf("second trial should stay queued behind grading: %+v", st)
	}
}

func TestPythonSchedulerRequiresOwnerForTrialStatus(t *testing.T) {
	q := newPythonScheduler(1)
	if state, pos := q.trialStatus("nobody"); state != "idle" || pos != 0 {
		t.Fatalf("idle state = %q %d", state, pos)
	}
}

func waitScheduler(t *testing.T, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !ready() {
		if time.Now().After(deadline) {
			t.Fatal("scheduler condition timed out")
		}
		time.Sleep(2 * time.Millisecond)
	}
}
