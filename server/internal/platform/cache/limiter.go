// Package cache contains rebuildable Redis state. MySQL remains the source
// of truth for authorization, registrations, and active model runs.
package cache

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

type Decision struct {
	Allowed    bool
	Remaining  int64
	RetryAfter time.Duration
	Degraded   bool
}

// Limiter uses one atomic script, so a crash between INCR and EXPIRE cannot leave
// a permanent counter. Local fallback is intentionally bounded and per process.
type Limiter struct {
	client   *redis.Client
	mu       sync.Mutex
	fallback map[string]bucket
	maxKeys  int
}
type bucket struct {
	count int64
	until time.Time
}

func NewLimiter(rawURL string) (*Limiter, error) {
	l := &Limiter{fallback: make(map[string]bucket), maxKeys: 10000}
	if rawURL != "" {
		opts, err := redis.ParseURL(rawURL)
		if err != nil {
			return nil, fmt.Errorf("invalid Redis URL: %w", err)
		}
		opts.DialTimeout = time.Second
		opts.ReadTimeout = time.Second
		opts.WriteTimeout = time.Second
		opts.MaxRetries = -1
		l.client = redis.NewClient(opts)
	}
	return l, nil
}
func (l *Limiter) Close() error {
	if l.client != nil {
		return l.client.Close()
	}
	return nil
}
func (l *Limiter) Configured() bool { return l.client != nil }

func (l *Limiter) AcquireModel(ctx context.Context, owner, token string) (bool, error) {
	if l.client == nil {
		return false, errors.New("shared quota unavailable")
	}
	return l.client.SetNX(ctx, "careerlab:model-lease:v1:"+owner, token, 125*time.Second).Result()
}

var releaseLease = redis.NewScript(`if redis.call('GET',KEYS[1])==ARGV[1] then return redis.call('DEL',KEYS[1]) end return 0`)

func (l *Limiter) ReleaseModel(ctx context.Context, owner, token string) error {
	if l.client == nil {
		return errors.New("shared quota unavailable")
	}
	return releaseLease.Run(ctx, l.client, []string{"careerlab:model-lease:v1:" + owner}, token).Err()
}
func (l *Limiter) Ping(ctx context.Context) error {
	if l.client == nil {
		return errors.New("Redis is not configured")
	}
	return l.client.Ping(ctx).Err()
}

var increment = redis.NewScript(`
local n = redis.call('INCR', KEYS[1])
if n == 1 then redis.call('PEXPIRE', KEYS[1], ARGV[1]) end
local ttl = redis.call('PTTL', KEYS[1])
if ttl < 0 then redis.call('PEXPIRE', KEYS[1], ARGV[1]); ttl = tonumber(ARGV[1]) end
return {n, ttl}
`)

// Allow falls back for ordinary authentication traffic. Expensive operations
// must set costly=true; loss of shared quota then fails closed instead of
// accidentally granting every replica a fresh expensive-operation budget.
func (l *Limiter) Allow(ctx context.Context, key string, limit int64, window time.Duration, costly bool) (Decision, error) {
	if limit < 1 || window < time.Millisecond {
		return Decision{}, errors.New("invalid quota")
	}
	if l.client != nil {
		result, err := increment.Run(ctx, l.client, []string{"careerlab:quota:v1:" + key}, window.Milliseconds()).Int64Slice()
		if err == nil && len(result) == 2 {
			remaining := limit - result[0]
			if remaining < 0 {
				remaining = 0
			}
			return Decision{Allowed: result[0] <= limit, Remaining: remaining, RetryAfter: time.Duration(result[1]) * time.Millisecond}, nil
		}
		if ctx.Err() != nil {
			return Decision{}, ctx.Err()
		}
		if costly {
			return Decision{Degraded: true}, errors.New("shared quota unavailable")
		}
	}
	if costly {
		return Decision{Degraded: true}, errors.New("shared quota is not configured")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if len(l.fallback) >= l.maxKeys {
		for k, b := range l.fallback {
			if !now.Before(b.until) {
				delete(l.fallback, k)
			}
		}
		if _, exists := l.fallback[key]; !exists && len(l.fallback) >= l.maxKeys {
			return Decision{Degraded: true}, errors.New("local quota capacity reached")
		}
	}
	b := l.fallback[key]
	if !now.Before(b.until) {
		b = bucket{until: now.Add(window)}
	}
	b.count++
	l.fallback[key] = b
	remaining := limit - b.count
	if remaining < 0 {
		remaining = 0
	}
	return Decision{Allowed: b.count <= limit, Remaining: remaining, RetryAfter: time.Until(b.until), Degraded: true}, nil
}
