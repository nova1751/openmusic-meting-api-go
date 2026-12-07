package httpapi

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/nova1751/openmusic-meting-api-go/internal/music"
)

const (
	catalogCacheTTL          = 2 * time.Minute
	assetCacheTTL            = 15 * time.Minute
	lookupCacheMaxEntries    = 1024
	lookupCacheMaxBytes      = 12 << 20
	lookupCacheMaxEntryBytes = 2 << 20
)

type cachedResult struct {
	result  music.Result
	expires time.Time
	size    int
	version uint64
}

type lookupCache struct {
	mu         sync.RWMutex
	entries    map[string]cachedResult
	totalBytes int
	group      singleflight.Group
	now        func() time.Time
	maxEntries int
	maxBytes   int
}

func (c *lookupCache) currentTime() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

func (c *lookupCache) limits() (int, int) {
	maxEntries := c.maxEntries
	if maxEntries <= 0 {
		maxEntries = lookupCacheMaxEntries
	}
	maxBytes := c.maxBytes
	if maxBytes <= 0 {
		maxBytes = lookupCacheMaxBytes
	}
	return maxEntries, maxBytes
}

// cacheTTLFor returns the read-through TTL for public, cookie-less read-only
// lookups. Ephemeral playback URLs, personal FM, and user-cookie requests are
// never cached.
func cacheTTLFor(req music.Request) time.Duration {
	if req.Cookie != "" {
		return 0
	}
	switch req.Type {
	case "lrc", "pic":
		return assetCacheTTL
	case "song", "playlist", "album", "artist", "search", "search_playlist",
		"dj", "dj_detail", "djprogram", "dj_hot", "search_dj":
		return catalogCacheTTL
	default:
		return 0
	}
}

func lookupCacheKey(req music.Request) string {
	var b strings.Builder
	b.Grow(len(req.Platform) + len(req.Type) + len(req.ID) + len(req.Format) + len(req.Quality) + 24)
	b.WriteString(req.Platform)
	b.WriteByte(0)
	b.WriteString(req.Type)
	b.WriteByte(0)
	b.WriteString(req.ID)
	b.WriteByte(0)
	b.WriteString(req.Format)
	b.WriteByte(0)
	b.WriteString(req.Quality)
	if req.Page.Explicit {
		b.WriteByte(0)
		b.WriteString(strconv.FormatInt(req.Page.Limit, 10))
		b.WriteByte(':')
		b.WriteString(strconv.FormatInt(req.Page.Offset, 10))
	}
	return b.String()
}

func estimateResultSize(r music.Result) int {
	size := 128 + len(r.Image) + len(r.Lyrics.Lyric) + len(r.Lyrics.Translation) +
		len(r.Lyrics.Romanized) + len(r.Lyrics.WordLyric) + len(r.Lyrics.WordFormat) + len(r.Lyrics.Source)
	for _, it := range r.Items {
		size += 160 + len(it.Name) + len(it.Artist) + len(it.Source) + len(it.Cover) +
			len(it.Creator) + len(it.ID) + len(it.Title) + len(it.Author) +
			len(it.URL) + len(it.Pic) + len(it.Lyric) + len(it.SongMID)
		if it.Album != nil {
			size += len(*it.Album)
		}
	}
	return size
}

func (c *lookupCache) get(key string, version uint64) (music.Result, bool) {
	c.mu.RLock()
	entry, ok := c.entries[key]
	c.mu.RUnlock()
	if !ok || entry.version != version || !c.currentTime().Before(entry.expires) {
		return music.Result{}, false
	}
	return entry.result, true
}

func (c *lookupCache) set(key string, version uint64, res music.Result, ttl time.Duration) {
	size := estimateResultSize(res)
	maxEntries, maxBytes := c.limits()
	if size > lookupCacheMaxEntryBytes || size > maxBytes {
		return
	}
	now := c.currentTime()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]cachedResult, 64)
	}
	if old, exists := c.entries[key]; exists {
		c.totalBytes -= old.size
		delete(c.entries, key)
	}
	overLimit := func() bool {
		return len(c.entries) >= maxEntries || c.totalBytes+size > maxBytes
	}
	if overLimit() {
		for k, v := range c.entries {
			if v.version != version || !now.Before(v.expires) {
				c.totalBytes -= v.size
				delete(c.entries, k)
			}
		}
		if overLimit() {
			type keyAge struct {
				key     string
				expires time.Time
				size    int
			}
			ordered := make([]keyAge, 0, len(c.entries))
			for k, v := range c.entries {
				ordered = append(ordered, keyAge{key: k, expires: v.expires, size: v.size})
			}
			sort.Slice(ordered, func(i, j int) bool { return ordered[i].expires.Before(ordered[j].expires) })
			targetCount := max(maxEntries/2, 1)
			for _, victim := range ordered {
				if !overLimit() && len(c.entries) <= targetCount {
					break
				}
				c.totalBytes -= victim.size
				delete(c.entries, victim.key)
			}
		}
	}
	c.entries[key] = cachedResult{result: res, expires: now.Add(ttl), size: size, version: version}
	c.totalBytes += size
}

func (c *lookupCache) getOrLoad(ctx context.Context, timeout time.Duration, key string, version uint64, ttl time.Duration, load func(context.Context) (music.Result, error)) (music.Result, error) {
	if cached, ok := c.get(key, version); ok {
		return cached, nil
	}
	if timeout <= 0 {
		timeout = 45 * time.Second
	}
	flightKey := key
	if version != 0 {
		flightKey = strconv.FormatUint(version, 36) + "\x00" + key
	}
	// Detached bounded timeout ensures caller-1 cancellation does not poison
	// coalesced waiters sharing the same singleflight lookup.
	ch := c.group.DoChan(flightKey, func() (any, error) {
		if cached, ok := c.get(key, version); ok {
			return cached, nil
		}
		fetchCtx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		res, err := load(fetchCtx)
		if err != nil {
			return music.Result{}, err
		}
		c.set(key, version, res, ttl)
		return res, nil
	})
	select {
	case out := <-ch:
		if out.Err != nil {
			return music.Result{}, out.Err
		}
		return out.Val.(music.Result), nil
	case <-ctx.Done():
		return music.Result{}, ctx.Err()
	}
}
