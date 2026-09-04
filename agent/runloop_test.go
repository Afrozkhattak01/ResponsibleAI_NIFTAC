package main

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunLoopCallsTickImmediatelyOnStart(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var calls int32
	done := make(chan struct{})
	go func() {
		runLoop(ctx, time.Hour, func() { atomic.AddInt32(&calls, 1) })
		close(done)
	}()

	time.Sleep(50 * time.Millisecond)
	cancel()
	<-done

	if atomic.LoadInt32(&calls) != 1 {
		t.Fatalf("expected exactly 1 immediate tick before the long interval elapses, got %d", calls)
	}
}

func TestRunLoopTicksRepeatedlyOnInterval(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var calls int32
	done := make(chan struct{})
	go func() {
		runLoop(ctx, 10*time.Millisecond, func() { atomic.AddInt32(&calls, 1) })
		close(done)
	}()

	time.Sleep(55 * time.Millisecond)
	cancel()
	<-done

	got := atomic.LoadInt32(&calls)
	if got < 3 {
		t.Fatalf("expected at least 3 ticks (1 immediate + several interval ticks) in 55ms at a 10ms interval, got %d", got)
	}
}

func TestRunLoopStopsPromptlyWhenContextCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())

	var calls int32
	done := make(chan struct{})
	go func() {
		runLoop(ctx, 5*time.Millisecond, func() { atomic.AddInt32(&calls, 1) })
		close(done)
	}()

	time.Sleep(20 * time.Millisecond)
	cancel()

	select {
	case <-done:
	case <-time.After(200 * time.Millisecond):
		t.Fatal("runLoop did not return promptly after context cancellation")
	}

	afterStop := atomic.LoadInt32(&calls)
	time.Sleep(30 * time.Millisecond)
	if atomic.LoadInt32(&calls) != afterStop {
		t.Fatal("runLoop kept ticking after it returned")
	}
}
