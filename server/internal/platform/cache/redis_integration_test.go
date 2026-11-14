package cache

import (
	"context"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRedisAtomicBudgetAndExpiry(t *testing.T) {
	raw := os.Getenv("REDIS_TEST_URL")
	if raw == "" {
		t.Skip("REDIS_TEST_URL not configured")
	}
	l, err := NewLimiter(raw)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err = l.Ping(ctx); err != nil {
		t.Fatal("configured Redis unavailable")
	}
	key := fmt.Sprintf("test:%d", time.Now().UnixNano())
	defer l.client.Del(context.Background(), "careerlab:quota:v1:"+key)
	var wg sync.WaitGroup
	var allowed, failed atomic.Int64
	for n := 0; n < 100; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d, err := l.Allow(ctx, key, 7, 2*time.Second, true)
			if err != nil {
				failed.Add(1)
			} else if d.Allowed {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()
	if allowed.Load() != 7 || failed.Load() != 0 {
		t.Fatalf("atomic budget allowed=%d failed=%d", allowed.Load(), failed.Load())
	}
	ttl, err := l.client.PTTL(ctx, "careerlab:quota:v1:"+key).Result()
	if err != nil || ttl <= 0 || ttl > 2*time.Second {
		t.Fatalf("counter missing finite expiry: %v %v", ttl, err)
	}
}

func TestRedisModelLeaseHasOneWinnerAndTokenBoundRelease(t *testing.T) {
	raw := os.Getenv("REDIS_TEST_URL")
	if raw == "" {
		t.Skip("REDIS_TEST_URL not configured")
	}
	l, err := NewLimiter(raw)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	owner := fmt.Sprintf("lease-test-%d", time.Now().UnixNano())
	defer l.client.Del(context.Background(), "careerlab:model-lease:v1:"+owner)
	var won atomic.Int64
	var winner string
	var mu sync.Mutex
	var wg sync.WaitGroup
	for n := 0; n < 100; n++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			token := fmt.Sprintf("test-token-%d", n)
			ok, err := l.AcquireModel(ctx, owner, token)
			if err != nil {
				t.Error("lease unavailable")
				return
			}
			if ok {
				won.Add(1)
				mu.Lock()
				winner = token
				mu.Unlock()
			}
		}(n)
	}
	wg.Wait()
	if won.Load() != 1 {
		t.Fatalf("lease winners=%d", won.Load())
	}
	if err = l.ReleaseModel(ctx, owner, "incorrect-token"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := l.AcquireModel(ctx, owner, "new-token"); ok {
		t.Fatal("incorrect token released live lease")
	}
	if err = l.ReleaseModel(ctx, owner, winner); err != nil {
		t.Fatal(err)
	}
	if ok, err := l.AcquireModel(ctx, owner, "new-token"); err != nil || !ok {
		t.Fatal("correct release did not free lease")
	}
	ttl, err := l.client.PTTL(ctx, "careerlab:model-lease:v1:"+owner).Result()
	if err != nil || ttl <= 0 || ttl > 125*time.Second {
		t.Fatal("lease missing finite expiry")
	}
}
