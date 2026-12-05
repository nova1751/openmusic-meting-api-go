package httpapi

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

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
}

func (c *loudnessCache) get(key string) (map[string]float64, bool) {
	c.mu.RLock()
	entry, ok := c.entries[key]
	c.mu.RUnlock()
	if !ok || time.Now().After(entry.expires) {
		return nil, false
	}
	out := make(map[string]float64, len(entry.fields))
	for k, v := range entry.fields {
		out[k] = v
	}
	return out, true
}

func (c *loudnessCache) set(key string, fields map[string]float64) {
	now := time.Now()
	copied := make(map[string]float64, len(fields))
	for k, v := range fields {
		copied[k] = v
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]loudnessEntry, 64)
	}
	if len(c.entries) >= loudnessCacheLimit {
		for k, v := range c.entries {
			if now.After(v.expires) {
				delete(c.entries, k)
			}
		}
		if len(c.entries) >= loudnessCacheLimit {
			clear(c.entries)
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
	if s.LoudnessURL == nil || s.LoudnessClient == nil {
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
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	link := result.Link
	if music.NormalizeQuality(req.Quality) != "standard" {
		req.Quality = "standard"
		if req.Cookie == "" {
			req.Cookie = result.PlaybackCookie
		}
		standard, err := provider.Lookup(ctx, req)
		if err != nil || s.wrapMedia(r, req.Platform, &standard.Link) != nil {
			return
		}
		link = standard.Link
	}
	media, err := url.Parse(link.URL)
	if err != nil || media.Hostname() == "" || (media.Scheme != "http" && media.Scheme != "https") {
		return
	}
	query := target.Query()
	query.Set("id", req.ID)
	query.Set("url", link.URL)
	target.RawQuery = query.Encode()
	var payload providerhttp.Object
	if providerhttp.JSON(ctx, s.LoudnessClient, http.MethodGet, target.String(), nil, nil, &payload) != nil {
		return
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
		result.Link.Loudness = fields
	}
}
