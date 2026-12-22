package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"time"
)

type rateBucket struct {
	tokens     float64
	lastRefill time.Time
}

// tokenRateLimiter enforces a thread-safe per-token request rate limit.
// Tokens are keyed exclusively by SHA-256 hex digest so raw credentials are never stored.
type tokenRateLimiter struct {
	mu       sync.Mutex
	capacity float64
	rate     float64 // tokens per second
	buckets  map[string]*rateBucket
	now      func() time.Time
}

func newTokenRateLimiter(requests int, window time.Duration) *tokenRateLimiter {
	if requests <= 0 || window <= 0 {
		return nil
	}
	return &tokenRateLimiter{
		capacity: float64(requests),
		rate:     float64(requests) / window.Seconds(),
		buckets:  make(map[string]*rateBucket),
		now:      time.Now,
	}
}

func hashTokenKey(rawToken string) string {
	sum := sha256.Sum256([]byte(rawToken))
	return hex.EncodeToString(sum[:])
}

func (l *tokenRateLimiter) allow(rawToken string) (bool, time.Duration) {
	if l == nil {
		return true, 0
	}
	key := hashTokenKey(rawToken)
	now := l.now()

	l.mu.Lock()
	defer l.mu.Unlock()

	b, ok := l.buckets[key]
	if !ok {
		l.buckets[key] = &rateBucket{
			tokens:     l.capacity - 1,
			lastRefill: now,
		}
		return true, 0
	}
	elapsed := now.Sub(b.lastRefill).Seconds()
	if elapsed > 0 {
		b.tokens += elapsed * l.rate
		if b.tokens > l.capacity {
			b.tokens = l.capacity
		}
		b.lastRefill = now
	}
	if b.tokens >= 1 {
		b.tokens -= 1
		return true, 0
	}
	needed := 1 - b.tokens
	retryAfter := time.Duration(needed/l.rate*float64(time.Second)) + time.Millisecond
	return false, retryAfter
}
