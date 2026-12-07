package sitegateway

import (
	"context"
	"sort"
	"sync"
	"time"
)

type swrEntry[V any] struct {
	value      V
	freshUntil time.Time
	staleUntil time.Time
	size       int
}

type swrFlight[V any] struct {
	done  chan struct{}
	value V
	err   error
}

type swrResult[V any] struct {
	value      V
	freshUntil time.Time
	staleUntil time.Time
	cacheable  bool
}

type swrCache[V any] struct {
	mu         sync.RWMutex
	entries    map[string]swrEntry[V]
	flights    map[string]*swrFlight[V]
	totalBytes int
	maxEntries int
	maxBytes   int
	sizeFn     func(V) int
	now        func() time.Time
	startBg    func(func(context.Context)) bool
}

func newSWRCache[V any](maxEntries, maxBytes int, sizeFn func(V) int, now func() time.Time, startBg func(func(context.Context)) bool) *swrCache[V] {
	return &swrCache[V]{
		entries:    make(map[string]swrEntry[V]),
		flights:    make(map[string]*swrFlight[V]),
		maxEntries: maxEntries,
		maxBytes:   maxBytes,
		sizeFn:     sizeFn,
		now:        now,
		startBg:    startBg,
	}
}

func (c *swrCache[V]) has(key string) bool {
	c.mu.RLock()
	_, ok := c.entries[key]
	c.mu.RUnlock()
	return ok
}

func (c *swrCache[V]) count() int {
	c.mu.RLock()
	n := len(c.entries)
	c.mu.RUnlock()
	return n
}

func (c *swrCache[V]) setMaxEntries(n int) {
	c.mu.Lock()
	c.maxEntries = n
	c.mu.Unlock()
}

func (c *swrCache[V]) load(ctx context.Context, key string, fetchTimeout, waitTimeout time.Duration, fetch func(context.Context) (swrResult[V], error)) (V, error) {
	now := c.now()
	c.mu.RLock()
	if cached, ok := c.entries[key]; ok {
		if now.Before(cached.freshUntil) {
			c.mu.RUnlock()
			return cached.value, nil
		}
		if now.Before(cached.staleUntil) {
			c.mu.RUnlock()
			c.refreshAsync(key, fetchTimeout, fetch)
			return cached.value, nil
		}
	}
	c.mu.RUnlock()

	c.mu.Lock()
	now = c.now()
	if cached, ok := c.entries[key]; ok {
		if now.Before(cached.freshUntil) {
			c.mu.Unlock()
			return cached.value, nil
		}
		if now.Before(cached.staleUntil) {
			c.mu.Unlock()
			c.refreshAsync(key, fetchTimeout, fetch)
			return cached.value, nil
		}
	}
	pending := c.flights[key]
	if pending == nil {
		pending = &swrFlight[V]{done: make(chan struct{})}
		c.flights[key] = pending
		c.mu.Unlock()
		if !c.startBg(func(bgCtx context.Context) { c.runFlight(bgCtx, key, fetchTimeout, pending, fetch) }) {
			var zero V
			c.finishFlight(key, pending, swrResult[V]{value: zero}, context.Canceled)
		}
	} else {
		c.mu.Unlock()
	}

	waitCtx := ctx
	var cancel context.CancelFunc
	if waitTimeout > 0 {
		waitCtx, cancel = context.WithTimeout(ctx, waitTimeout)
		defer cancel()
	}
	select {
	case <-pending.done:
		return pending.value, pending.err
	case <-waitCtx.Done():
		var zero V
		return zero, waitCtx.Err()
	}
}

func (c *swrCache[V]) refreshAsync(key string, fetchTimeout time.Duration, fetch func(context.Context) (swrResult[V], error)) {
	c.mu.Lock()
	if cached, ok := c.entries[key]; ok && c.now().Before(cached.freshUntil) {
		c.mu.Unlock()
		return
	}
	if c.flights[key] != nil {
		c.mu.Unlock()
		return
	}
	pending := &swrFlight[V]{done: make(chan struct{})}
	c.flights[key] = pending
	c.mu.Unlock()

	if !c.startBg(func(bgCtx context.Context) { c.runFlight(bgCtx, key, fetchTimeout, pending, fetch) }) {
		var zero V
		c.finishFlight(key, pending, swrResult[V]{value: zero}, context.Canceled)
	}
}

func (c *swrCache[V]) runFlight(bgCtx context.Context, key string, fetchTimeout time.Duration, pending *swrFlight[V], fetch func(context.Context) (swrResult[V], error)) {
	var res swrResult[V]
	var err error
	defer func() {
		c.finishFlight(key, pending, res, err)
	}()
	fetchCtx, cancel := context.WithTimeout(bgCtx, fetchTimeout)
	defer cancel()
	res, err = fetch(fetchCtx)
}

func (c *swrCache[V]) finishFlight(key string, pending *swrFlight[V], res swrResult[V], err error) {
	c.mu.Lock()
	pending.value, pending.err = res.value, err
	if err == nil && res.cacheable {
		c.putLocked(key, res)
	}
	if c.flights[key] == pending {
		delete(c.flights, key)
	}
	close(pending.done)
	c.mu.Unlock()
}

func (c *swrCache[V]) putLocked(key string, res swrResult[V]) {
	newSize := 0
	if c.sizeFn != nil {
		newSize = c.sizeFn(res.value)
	}
	if old, exists := c.entries[key]; exists {
		c.totalBytes -= old.size
		delete(c.entries, key)
	}
	if c.maxBytes > 0 && newSize > c.maxBytes {
		return
	}
	overLimit := func() bool {
		if c.maxEntries > 0 && len(c.entries) >= c.maxEntries {
			return true
		}
		return c.maxBytes > 0 && c.totalBytes+newSize > c.maxBytes
	}
	if overLimit() {
		now := c.now()
		for k, v := range c.entries {
			if !now.Before(v.staleUntil) {
				c.totalBytes -= v.size
				delete(c.entries, k)
			}
		}
		if overLimit() {
			for k, v := range c.entries {
				if !now.Before(v.freshUntil) {
					c.totalBytes -= v.size
					delete(c.entries, k)
				}
			}
		}
		if overLimit() {
			type keyAge struct {
				key   string
				fresh time.Time
				size  int
			}
			ordered := make([]keyAge, 0, len(c.entries))
			for k, v := range c.entries {
				ordered = append(ordered, keyAge{key: k, fresh: v.freshUntil, size: v.size})
			}
			sort.Slice(ordered, func(i, j int) bool { return ordered[i].fresh.Before(ordered[j].fresh) })
			targetCount := max(c.maxEntries/2, 1)
			for _, item := range ordered {
				if !overLimit() && (c.maxEntries <= 0 || len(c.entries) <= targetCount) {
					break
				}
				c.totalBytes -= item.size
				delete(c.entries, item.key)
			}
		}
	}
	c.entries[key] = swrEntry[V]{
		value:      res.value,
		freshUntil: res.freshUntil,
		staleUntil: res.staleUntil,
		size:       newSize,
	}
	c.totalBytes += newSize
}
