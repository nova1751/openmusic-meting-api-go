package sitegateway

import (
	"math"
	"sync"
	"time"
)

const (
	defaultRatePerMinute = 180
	defaultRateBurst     = 45
	maxRateClients       = 10_000
	rateIdleExpiry       = 5 * time.Minute
	ratePruneInterval    = 30 * time.Second
)

type tokenBucket struct {
	tokens   float64
	lastSeen time.Time
}

type rateLimiter struct {
	mu          sync.Mutex
	ratePerSec  float64
	burst       float64
	limitPerMin int
	clients     map[string]*tokenBucket
	lastPrune   time.Time
	now         func() time.Time
}

func newRateLimiter(requestsPerMinute, burst int, now func() time.Time) *rateLimiter {
	if requestsPerMinute <= 0 {
		requestsPerMinute = defaultRatePerMinute
	}
	if burst <= 0 {
		burst = defaultRateBurst
	}
	if now == nil {
		now = time.Now
	}
	return &rateLimiter{
		ratePerSec:  float64(requestsPerMinute) / 60.0,
		burst:       float64(burst),
		limitPerMin: requestsPerMinute,
		clients:     make(map[string]*tokenBucket, 64),
		lastPrune:   now(),
		now:         now,
	}
}

func (l *rateLimiter) allow(key string) (allowed bool, remaining int, retryAfterSec int) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	bucket, ok := l.clients[key]
	if !ok {
		l.maintainLocked(now)
		bucket = &tokenBucket{tokens: l.burst, lastSeen: now}
		l.clients[key] = bucket
	} else {
		if elapsed := now.Sub(bucket.lastSeen).Seconds(); elapsed > 0 {
			bucket.tokens = min(l.burst, bucket.tokens+elapsed*l.ratePerSec)
		}
		bucket.lastSeen = now
	}

	if bucket.tokens >= 1 {
		bucket.tokens--
		return true, int(bucket.tokens), 0
	}
	wait := int(math.Ceil((1.0 - bucket.tokens) / l.ratePerSec))
	if wait < 1 {
		wait = 1
	}
	return false, 0, wait
}

func (l *rateLimiter) maintainLocked(now time.Time) {
	if len(l.clients) < maxRateClients && now.Sub(l.lastPrune) < ratePruneInterval {
		return
	}
	l.lastPrune = now
	for k, b := range l.clients {
		if now.Sub(b.lastSeen) >= rateIdleExpiry {
			delete(l.clients, k)
		}
	}
	if len(l.clients) < maxRateClients {
		return
	}
	var oldestKey string
	var oldestTime time.Time
	for k, b := range l.clients {
		if oldestKey == "" || b.lastSeen.Before(oldestTime) {
			oldestKey, oldestTime = k, b.lastSeen
		}
	}
	if oldestKey != "" {
		delete(l.clients, oldestKey)
	}
}
