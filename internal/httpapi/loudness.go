package httpapi

import (
	"context"
	"errors"
	"maps"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/nova1751/openmusic-meting-api-go/internal/music"
	"github.com/nova1751/openmusic-meting-api-go/internal/providerhttp"
)

const (
	loudnessCacheTTL   = time.Hour
	loudnessCacheLimit = 2048
)

type loudnessEntry struct {
	fields  map[string]float64
	expires time.Time
}

type loudnessCache struct {
	mu      sync.RWMutex
	entries map[string]loudnessEntry
	group   singleflight.Group
}

func (c *loudnessCache) get(key string) (map[string]float64, bool) {
	c.mu.RLock()
	entry, ok := c.entries[key]
	c.mu.RUnlock()
	if !ok || time.Now().After(entry.expires) {
		return nil, false
	}
	return maps.Clone(entry.fields), true
}

func (c *loudnessCache) set(key string, fields map[string]float64) {
	now := time.Now()
	copied := maps.Clone(fields)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]loudnessEntry, 64)
	}
	if _, exists := c.entries[key]; !exists && len(c.entries) >= loudnessCacheLimit {
		for k, v := range c.entries {
			if now.After(v.expires) {
				delete(c.entries, k)
			}
		}
		if len(c.entries) >= loudnessCacheLimit {
			type item struct {
				key     string
				expires time.Time
			}
			ordered := make([]item, 0, len(c.entries))
			for k, v := range c.entries {
				ordered = append(ordered, item{key: k, expires: v.expires})
			}
			sort.Slice(ordered, func(i, j int) bool { return ordered[i].expires.Before(ordered[j].expires) })
			for _, victim := range ordered[:max(len(ordered)/2, 1)] {
				delete(c.entries, victim.key)
			}
		}
	}
	c.entries[key] = loudnessEntry{fields: copied, expires: now.Add(loudnessCacheTTL)}
}

func (s *Server) wrapMedia(r *http.Request, platform string, link *music.Link) error {
	if platform != "qishui" || link.PlayAuth == "" {
		return nil
	}
	if s.Audio == nil {
		return errors.New("Qishui audio service is unavailable")
	}
	params, err := s.Audio.Issue(*link)
	if err == nil {
		link.URL = strings.TrimSuffix(s.apiBase(r), "/api") + "/audio/qishui?" + params.Encode()
	}
	return err
}

func (s *Server) augmentLoudness(r *http.Request, provider music.Provider, req music.Request, result *music.Result) {
	// Skip when the client opts out, the provider already returned native loudness
	// (NetEase/Kugou/Qishui), or for Qishui whose /audio/qishui proxy requires auth headers.
	if req.SkipLoudness || len(result.Link.Loudness) > 0 || req.Platform == "qishui" || s.LoudnessURL == nil || s.LoudnessClient == nil {
		return
	}
	rawURL := s.LoudnessURL()
	target, err := url.Parse(rawURL)
	if err != nil || target.Hostname() == "" || target.User != nil || target.Fragment != "" || (target.Scheme != "https" && target.Scheme != "http") {
		return
	}
	cacheKey := req.Platform + ":" + req.ID
	if cached, ok := s.loudness.get(cacheKey); ok {
		result.Link.Loudness = cached
		return
	}
	initialLink := result.Link
	probeReq := req
	ch := s.loudness.group.DoChan(cacheKey, func() (any, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		link := initialLink
		if music.NormalizeQuality(probeReq.Quality) != "standard" {
			probeReq.Quality = "standard"
			if probeReq.Cookie == "" {
				probeReq.Cookie = result.PlaybackCookie
			}
			standard, err := provider.Lookup(ctx, probeReq)
			if err != nil {
				return nil, err
			}
			link = standard.Link
		}
		media, err := url.Parse(link.URL)
		if err != nil || media.Hostname() == "" || (media.Scheme != "http" && media.Scheme != "https") {
			return nil, errors.New("invalid media url")
		}
		endpoint := *target
		query := endpoint.Query()
		query.Set("id", probeReq.ID)
		query.Set("url", link.URL)
		endpoint.RawQuery = query.Encode()
		var payload providerhttp.Object
		if err := providerhttp.JSON(ctx, s.LoudnessClient, http.MethodGet, endpoint.String(), nil, nil, &payload); err != nil {
			return nil, err
		}
		info := payload.Object("loudness")
		fields := map[string]float64{}
		for _, key := range []string{"gain", "peak"} {
			if value := info.Text(key); value != "" {
				n, err := strconv.ParseFloat(value, 64)
				if err == nil && !math.IsNaN(n) && !math.IsInf(n, 0) {
					fields[key] = n
				}
			}
		}
		if len(fields) > 0 {
			s.loudness.set(cacheKey, fields)
		}
		return fields, nil
	})
	select {
	case res := <-ch:
		if res.Err == nil {
			if fields, ok := res.Val.(map[string]float64); ok && len(fields) > 0 {
				result.Link.Loudness = maps.Clone(fields)
			}
		}
	case <-r.Context().Done():
	}
}
