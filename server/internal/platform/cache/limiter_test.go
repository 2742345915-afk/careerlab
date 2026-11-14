package cache

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestFallbackIsBoundedAndCostlyRequestsFailClosed(t *testing.T) {
	l, _ := NewLimiter("")
	l.maxKeys = 2
	var allowed atomic.Int64
	var wg sync.WaitGroup
	for n := 0; n < 100; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d, err := l.Allow(context.Background(), "login:one-ip", 7, time.Minute, false)
			if err == nil && d.Allowed {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()
	if allowed.Load() != 7 {
		t.Fatalf("allowed=%d", allowed.Load())
	}
	if d, err := l.Allow(context.Background(), "costly", 10, time.Minute, true); err == nil || d.Allowed {
		t.Fatal("missing shared quota granted a costly request")
	}
	l.Allow(context.Background(), "second", 1, time.Minute, false)
	if _, err := l.Allow(context.Background(), "third", 1, time.Minute, false); err == nil {
		t.Fatal("unbounded fallback key allocation")
	}
}

func TestRedisFailureDoesNotGrantCostlyBudget(t *testing.T) {
	l, err := NewLimiter("redis://127.0.0.1:1/0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if d, err := l.Allow(ctx, "model", 1, time.Minute, true); err == nil || d.Allowed {
		t.Fatal("Redis failure granted expensive budget")
	}
	if d, err := l.Allow(ctx, "login", 1, time.Minute, false); err != nil || !d.Allowed || !d.Degraded {
		t.Fatalf("ordinary login fallback: %+v %v", d, err)
	}
}
