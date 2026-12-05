// Package sitegateway restricts an anonymous website to configured collections.
// It is intended to sit behind an independently rate-limited reverse proxy.
package sitegateway

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nova1751/openmusic-meting-api-go/internal/music"
	"github.com/nova1751/openmusic-meting-api-go/internal/providerhttp"
)

const (
	defaultCollectionFreshTTL = 15 * time.Minute
	defaultCollectionStaleTTL = 24 * time.Hour
	defaultAssetFreshTTL      = time.Hour
	defaultAssetStaleTTL      = 24 * time.Hour
	defaultURLFreshTTL        = 2 * time.Minute
	defaultMaxAssets          = 512
	defaultMaxAssetBytes      = 16 << 20
	maxCachedAssetBytes       = 256 << 10
	minAssetGzipBytes         = 512
	maxRateLimitSetting       = 100_000
)

type Collection struct {
	Server  string `json:"server"`
	Type    string `json:"type"`
	ID      string `json:"id"`
	Quality string `json:"quality,omitempty"`
}

type RateLimitConfig struct {
	RequestsPerMinute int  `json:"requestsPerMinute,omitempty"`
	Burst             int  `json:"burst,omitempty"`
	Disabled          bool `json:"disabled,omitempty"`
}

type Config struct {
	PublicBase      string           `json:"publicBase"`
	Origins         []string         `json:"origins"`
	Collections     []Collection     `json:"collections"`
	DefaultQuality  string           `json:"defaultQuality,omitempty"`
	AllowJSONLyrics bool             `json:"allowJSONLyrics,omitempty"`
	ClientIPHeader  string           `json:"clientIPHeader,omitempty"`
	RateLimit       *RateLimitConfig `json:"rateLimit,omitempty"`
}

type collectionData struct {
	rawJSON    []byte
	gzipJSON   []byte
	etag       string
	permitted  map[string]bool
	urlQuality map[string]string
	freshUntil time.Time
	staleUntil time.Time
}

type flight struct {
	done chan struct{}
	data collectionData
	err  error
}

type assetData struct {
	status      int
	contentType string
	location    string
	rawBody     []byte
	gzipBody    []byte
	etag        string
	cacheable   bool
	freshUntil  time.Time
	staleUntil  time.Time
}

func (a assetData) size() int {
	return len(a.rawBody) + len(a.gzipBody) + len(a.location) + len(a.contentType) + len(a.etag)
}

type assetFlight struct {
	done chan struct{}
	data assetData
	err  error
}

type Gateway struct {
	upstream        http.Handler
	token           string
	requireSecret   bool
	secret          [32]byte
	base            *url.URL
	origins         map[string]bool
	collections     []Collection
	defaultQuality  string
	allowJSONLyrics bool
	clientIPHeader  string
	limiter         *rateLimiter

	now                func() time.Time
	collectionFreshTTL time.Duration
	collectionStaleTTL time.Duration
	assetFreshTTL      time.Duration
	assetStaleTTL      time.Duration
	urlFreshTTL        time.Duration
	maxAssets          int
	maxAssetBytes      int

	mu      sync.RWMutex
	cache   map[string]collectionData
	flights map[string]*flight

	assetMu      sync.RWMutex
	assets       map[string]assetData
	assetBytes   int
	assetFlights map[string]*assetFlight

	bgMu      sync.Mutex
	bgCtx     context.Context
	bgStopped bool
	bgWG      sync.WaitGroup
}

func canonicalHTTPSOrigin(raw string, allowRootSlash bool) (*url.URL, string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Host == "" || u.User != nil ||
		u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return nil, "", errors.New("invalid https origin")
	}
	if u.Path != "" && !(allowRootSlash && u.Path == "/") {
		return nil, "", errors.New("unexpected origin path")
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return nil, "", errors.New("missing origin host")
	}
	port := u.Port()
	if port == "443" {
		port = ""
	}
	canonicalHost := host
	if strings.Contains(host, ":") {
		canonicalHost = "[" + host + "]"
	}
	if port != "" {
		canonicalHost += ":" + port
	}
	canonical := &url.URL{Scheme: "https", Host: canonicalHost}
	return canonical, canonical.String(), nil
}

func New(upstream http.Handler, token, secret string, cfg Config) (*Gateway, error) {
	base, _, err := canonicalHTTPSOrigin(cfg.PublicBase, true)
	if err != nil {
		return nil, errors.New("invalid site gateway public base")
	}
	if upstream == nil || len(token) < 32 ||
		len(cfg.Origins) == 0 || len(cfg.Collections) == 0 || len(cfg.Collections) > 32 {
		return nil, errors.New("incomplete site gateway configuration")
	}
	if secret != "" && len(secret) < 32 {
		return nil, errors.New("MUSIC_ORIGIN_SECRET must be empty or at least 32 characters")
	}
	clientIPHeader := strings.TrimSpace(cfg.ClientIPHeader)
	if clientIPHeader != "" {
		if !providerhttp.ValidHeaderName(clientIPHeader) {
			return nil, errors.New("invalid site gateway clientIPHeader")
		}
		clientIPHeader = http.CanonicalHeaderKey(clientIPHeader)
	}
	if cfg.RateLimit != nil {
		if cfg.RateLimit.RequestsPerMinute < 0 || cfg.RateLimit.RequestsPerMinute > maxRateLimitSetting ||
			cfg.RateLimit.Burst < 0 || cfg.RateLimit.Burst > maxRateLimitSetting {
			return nil, errors.New("invalid site gateway rateLimit configuration")
		}
	}
	defaultQuality := strings.ToLower(strings.TrimSpace(cfg.DefaultQuality))
	collections := make([]Collection, len(cfg.Collections))
	seen := make(map[string]bool)
	for i, c := range cfg.Collections {
		c.Quality = strings.ToLower(strings.TrimSpace(c.Quality))
		key := collectionKey(c)
		if (c.Server != "netease" && c.Server != "tencent") ||
			(c.Type != "playlist" && !(c.Server == "netease" && c.Type == "album")) ||
			c.ID == "" || len(c.ID) > 256 || seen[key] {
			return nil, errors.New("invalid site gateway collection")
		}
		if c.Quality != "" && !music.ValidQuality(c.Server, c.Quality) {
			return nil, errors.New("invalid site gateway collection quality")
		}
		if defaultQuality != "" && !music.ValidQuality(c.Server, defaultQuality) {
			return nil, errors.New("invalid site gateway defaultQuality")
		}
		seen[key] = true
		collections[i] = c
	}
	g := &Gateway{
		upstream:           upstream,
		token:              token,
		requireSecret:      secret != "",
		base:               base,
		origins:            make(map[string]bool),
		collections:        collections,
		defaultQuality:     defaultQuality,
		allowJSONLyrics:    cfg.AllowJSONLyrics,
		clientIPHeader:     clientIPHeader,
		now:                time.Now,
		collectionFreshTTL: defaultCollectionFreshTTL,
		collectionStaleTTL: defaultCollectionStaleTTL,
		assetFreshTTL:      defaultAssetFreshTTL,
		assetStaleTTL:      defaultAssetStaleTTL,
		urlFreshTTL:        defaultURLFreshTTL,
		maxAssets:          defaultMaxAssets,
		maxAssetBytes:      defaultMaxAssetBytes,
		cache:              make(map[string]collectionData),
		flights:            make(map[string]*flight),
		assets:             make(map[string]assetData),
		assetFlights:       make(map[string]*assetFlight),
		bgCtx:              context.Background(),
	}
	if g.requireSecret {
		g.secret = sha256.Sum256([]byte(secret))
	}
	if cfg.RateLimit == nil || !cfg.RateLimit.Disabled {
		rpm, burst := 0, 0
		if cfg.RateLimit != nil {
			rpm, burst = cfg.RateLimit.RequestsPerMinute, cfg.RateLimit.Burst
		}
		g.limiter = newRateLimiter(rpm, burst, func() time.Time { return g.now() })
	}
	for _, origin := range cfg.Origins {
		_, canonical, err := canonicalHTTPSOrigin(origin, false)
		if err != nil {
			return nil, errors.New("invalid site gateway origin")
		}
		g.origins[canonical] = true
	}
	return g, nil
}

// RequireSecret reports whether the gateway enforces X-Music-Origin-Key.
func (g *Gateway) RequireSecret() bool { return g.requireSecret }

// RateLimitEnabled reports whether the built-in per-IP rate limiter is active.
func (g *Gateway) RateLimitEnabled() bool { return g.limiter != nil }

// ClientIPHeader returns the configured trusted client IP header, if any.
func (g *Gateway) ClientIPHeader() string { return g.clientIPHeader }

// BindContext associates the gateway's background refreshes with ctx before serving requests.
func (g *Gateway) BindContext(ctx context.Context) {
	if ctx == nil {
		return
	}
	g.bgMu.Lock()
	g.bgCtx = ctx
	g.bgMu.Unlock()
}

// Warm preloads all configured collections on startup and waits for any
// background stale-while-revalidate refreshes to finish before returning on ctx cancellation.
func (g *Gateway) Warm(ctx context.Context) {
	g.BindContext(ctx)

	var wg sync.WaitGroup
	for _, collection := range g.collections {
		wg.Go(func() {
			warmCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			_, _ = g.load(warmCtx, collection)
		})
	}
	wg.Wait()
	<-ctx.Done()
	g.bgMu.Lock()
	g.bgStopped = true
	g.bgMu.Unlock()
	g.bgWG.Wait()
}

func (g *Gateway) startBackground(fn func(context.Context)) bool {
	g.bgMu.Lock()
	if g.bgStopped || g.bgCtx.Err() != nil {
		g.bgMu.Unlock()
		return false
	}
	ctx := g.bgCtx
	g.bgWG.Add(1)
	g.bgMu.Unlock()
	go func() {
		defer g.bgWG.Done()
		fn(ctx)
	}()
	return true
}

func collectionKey(c Collection) string { return c.Server + ":" + c.Type + ":" + c.ID }

func assetKey(server, kind, variant, id string) string {
	return server + ":" + kind + ":" + variant + ":" + id
}

type recorder struct {
	header http.Header
	status int
	body   bytes.Buffer
	err    error
}

func (w *recorder) Header() http.Header { return w.header }
func (w *recorder) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}
func (w *recorder) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if w.body.Len()+len(data) > 4<<20 {
		w.err = errors.New("site gateway response exceeds limit")
		return 0, w.err
	}
	return w.body.Write(data)
}

func (g *Gateway) internal(ctx context.Context, target string) (*recorder, error) {
	var nonce [18]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, err
	}
	claims, err := json.Marshal(map[string]any{"v": 1, "sub": "openmusic:system", "purpose": "system",
		"ts": g.now().Unix(), "nonce": base64.RawURLEncoding.EncodeToString(nonce[:])})
	if err != nil {
		return nil, err
	}
	assertion := base64.RawURLEncoding.EncodeToString(claims)
	bodyHash := sha256.Sum256(nil)
	mac := hmac.New(sha256.New, []byte(g.token))
	_, _ = mac.Write([]byte(strings.Join([]string{assertion, "GET", target, hex.EncodeToString(bodyHash[:])}, "\n")))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1"+target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+g.token)
	req.Header.Set("X-OpenMusic-Assertion", assertion)
	req.Header.Set("X-OpenMusic-Signature", base64.RawURLEncoding.EncodeToString(mac.Sum(nil)))
	rec := &recorder{header: make(http.Header)}
	g.upstream.ServeHTTP(rec, req)
	if rec.err != nil {
		return nil, rec.err
	}
	if rec.status == 0 {
		rec.status = http.StatusOK
	}
	return rec, nil
}

func (g *Gateway) apiURL(server, kind, id string) string {
	u := *g.base
	u.Path = "/api"
	u.RawQuery = url.Values{"server": {server}, "type": {kind}, "id": {id}}.Encode()
	return u.String()
}

func (g *Gateway) load(ctx context.Context, c Collection) (collectionData, error) {
	key := collectionKey(c)
	now := g.now()
	g.mu.RLock()
	if cached, ok := g.cache[key]; ok {
		if now.Before(cached.freshUntil) {
			g.mu.RUnlock()
			return cached, nil
		}
		if now.Before(cached.staleUntil) {
			g.mu.RUnlock()
			g.refreshCollectionAsync(key, c)
			return cached, nil
		}
	}
	g.mu.RUnlock()

	g.mu.Lock()
	now = g.now()
	if cached, ok := g.cache[key]; ok {
		if now.Before(cached.freshUntil) {
			g.mu.Unlock()
			return cached, nil
		}
		if now.Before(cached.staleUntil) {
			g.mu.Unlock()
			g.refreshCollectionAsync(key, c)
			return cached, nil
		}
	}
	pending := g.flights[key]
	if pending == nil {
		pending = &flight{done: make(chan struct{})}
		g.flights[key] = pending
		g.mu.Unlock()
		// Run with a detached bounded context so caller-1 cancellation does not poison waiting callers.
		started := g.startBackground(func(bgCtx context.Context) {
			g.runCollectionFlight(bgCtx, key, c, pending)
		})
		if !started {
			g.finishCollectionFlight(key, pending, collectionData{}, context.Canceled)
		}
	} else {
		g.mu.Unlock()
	}
	select {
	case <-pending.done:
		return pending.data, pending.err
	case <-ctx.Done():
		return collectionData{}, ctx.Err()
	}
}

func (g *Gateway) runCollectionFlight(bgCtx context.Context, key string, c Collection, pending *flight) {
	var data collectionData
	err := errors.New("music collection unavailable")
	defer func() {
		g.finishCollectionFlight(key, pending, data, err)
	}()
	fetchCtx, cancel := context.WithTimeout(bgCtx, 20*time.Second)
	defer cancel()
	data, err = g.loadCollection(fetchCtx, c)
}

func (g *Gateway) finishCollectionFlight(key string, pending *flight, data collectionData, err error) {
	g.mu.Lock()
	pending.data, pending.err = data, err
	if err == nil {
		g.cache[key] = data
	}
	if g.flights[key] == pending {
		delete(g.flights, key)
	}
	close(pending.done)
	g.mu.Unlock()
}

func (g *Gateway) refreshCollectionAsync(key string, c Collection) {
	g.mu.Lock()
	if cached, ok := g.cache[key]; ok && g.now().Before(cached.freshUntil) {
		g.mu.Unlock()
		return
	}
	if g.flights[key] != nil {
		g.mu.Unlock()
		return
	}
	pending := &flight{done: make(chan struct{})}
	g.flights[key] = pending
	g.mu.Unlock()

	if !g.startBackground(func(bgCtx context.Context) {
		g.runCollectionFlight(bgCtx, key, c, pending)
	}) {
		g.finishCollectionFlight(key, pending, collectionData{}, context.Canceled)
	}
}

func (g *Gateway) loadCollection(ctx context.Context, c Collection) (collectionData, error) {
	q := url.Values{"server": {c.Server}, "type": {c.Type}, "id": {c.ID}}
	response, err := g.internal(ctx, "/api?"+q.Encode())
	if err != nil || response.status != http.StatusOK {
		return collectionData{}, errors.New("music collection unavailable")
	}
	decoder := json.NewDecoder(bytes.NewReader(response.body.Bytes()))
	decoder.UseNumber()
	var tracks []map[string]any
	if decoder.Decode(&tracks) != nil || tracks == nil || len(tracks) > 3000 {
		return collectionData{}, errors.New("invalid music collection")
	}
	allowed := make(map[string]bool)
	urlQuality := make(map[string]string)
	effectiveQuality := c.Quality
	if effectiveQuality == "" {
		effectiveQuality = g.defaultQuality
	}
	filtered := make([]map[string]any, 0, len(tracks))
	for _, track := range tracks {
		if track == nil {
			continue
		}
		for _, kind := range []string{"url", "pic", "lrc"} {
			value := ""
			switch typed := track[kind].(type) {
			case string:
				value = typed
			case json.Number:
				if _, err := strconv.ParseUint(string(typed), 10, 64); err == nil {
					value = g.apiURL(c.Server, kind, string(typed))
				}
			}
			if value == "" || strings.HasPrefix(value, "@") {
				track[kind] = ""
				continue
			}
			parsed, err := url.Parse(value)
			if err != nil {
				track[kind] = ""
				continue
			}
			parsed = g.base.ResolveReference(parsed)
			if parsed.Scheme == g.base.Scheme && strings.EqualFold(parsed.Host, g.base.Host) && parsed.Path == "/api" {
				q := parsed.Query()
				id := q.Get("id")
				if q.Get("server") != c.Server || q.Get("type") != kind || id == "" || len(id) > 256 {
					track[kind] = ""
					continue
				}
				allowed[kind+":"+id] = true
				if kind == "url" && effectiveQuality != "" {
					urlQuality[id] = effectiveQuality
				}
				track[kind] = g.apiURL(c.Server, kind, id)
			} else if parsed.Scheme == "https" && parsed.Host != "" && parsed.User == nil {
				track[kind] = parsed.String()
			} else {
				track[kind] = ""
			}
		}
		filtered = append(filtered, track)
	}
	var rawBuf bytes.Buffer
	if err := json.NewEncoder(&rawBuf).Encode(filtered); err != nil {
		return collectionData{}, err
	}
	rawJSON := rawBuf.Bytes()
	etag := makeETag(rawJSON)
	var gzipJSON []byte
	if len(rawJSON) >= 1024 {
		if gz, err := providerhttp.GzipBytes(rawJSON, gzip.BestCompression); err == nil && len(gz) < len(rawJSON) {
			gzipJSON = gz
		}
	}
	now := g.now()
	return collectionData{
		rawJSON:    rawJSON,
		gzipJSON:   gzipJSON,
		etag:       etag,
		permitted:  allowed,
		urlQuality: urlQuality,
		freshUntil: now.Add(g.collectionFreshTTL),
		staleUntil: now.Add(g.collectionStaleTTL),
	}, nil
}

func (g *Gateway) loadAsset(ctx context.Context, server, kind, variant, id string) (assetData, error) {
	key := assetKey(server, kind, variant, id)
	now := g.now()
	g.assetMu.RLock()
	if cached, ok := g.assets[key]; ok {
		if now.Before(cached.freshUntil) {
			g.assetMu.RUnlock()
			return cached, nil
		}
		if now.Before(cached.staleUntil) {
			g.assetMu.RUnlock()
			g.refreshAssetAsync(key, server, kind, variant, id)
			return cached, nil
		}
	}
	g.assetMu.RUnlock()

	g.assetMu.Lock()
	now = g.now()
	if cached, ok := g.assets[key]; ok {
		if now.Before(cached.freshUntil) {
			g.assetMu.Unlock()
			return cached, nil
		}
		if now.Before(cached.staleUntil) {
			g.assetMu.Unlock()
			g.refreshAssetAsync(key, server, kind, variant, id)
			return cached, nil
		}
	}
	pending := g.assetFlights[key]
	if pending == nil {
		pending = &assetFlight{done: make(chan struct{})}
		g.assetFlights[key] = pending
		g.assetMu.Unlock()
		started := g.startBackground(func(bgCtx context.Context) {
			g.runAssetFlight(bgCtx, key, server, kind, variant, id, pending)
		})
		if !started {
			g.finishAssetFlight(key, pending, assetData{}, context.Canceled)
		}
	} else {
		g.assetMu.Unlock()
	}
	select {
	case <-pending.done:
		return pending.data, pending.err
	case <-ctx.Done():
		return assetData{}, ctx.Err()
	}
}

func (g *Gateway) runAssetFlight(bgCtx context.Context, key, server, kind, variant, id string, pending *assetFlight) {
	var data assetData
	err := errors.New("music asset unavailable")
	defer func() {
		g.finishAssetFlight(key, pending, data, err)
	}()
	fetchCtx, cancel := context.WithTimeout(bgCtx, 15*time.Second)
	defer cancel()
	data, err = g.fetchAsset(fetchCtx, server, kind, variant, id)
}

func (g *Gateway) finishAssetFlight(key string, pending *assetFlight, data assetData, err error) {
	g.assetMu.Lock()
	pending.data, pending.err = data, err
	if err == nil && data.cacheable {
		g.putAssetLocked(key, data)
	}
	if g.assetFlights[key] == pending {
		delete(g.assetFlights, key)
	}
	close(pending.done)
	g.assetMu.Unlock()
}

func (g *Gateway) refreshAssetAsync(key, server, kind, variant, id string) {
	g.assetMu.Lock()
	if cached, ok := g.assets[key]; ok && g.now().Before(cached.freshUntil) {
		g.assetMu.Unlock()
		return
	}
	if g.assetFlights[key] != nil {
		g.assetMu.Unlock()
		return
	}
	pending := &assetFlight{done: make(chan struct{})}
	g.assetFlights[key] = pending
	g.assetMu.Unlock()

	if !g.startBackground(func(bgCtx context.Context) {
		g.runAssetFlight(bgCtx, key, server, kind, variant, id, pending)
	}) {
		g.finishAssetFlight(key, pending, assetData{}, context.Canceled)
	}
}

// putAssetLocked stores an entry while bounding both entry count and total bytes.
func (g *Gateway) putAssetLocked(key string, data assetData) {
	newSize := data.size()
	if old, exists := g.assets[key]; exists {
		g.assetBytes -= old.size()
		delete(g.assets, key)
	}
	if g.maxAssetBytes > 0 && newSize > g.maxAssetBytes {
		return
	}
	overLimit := func() bool {
		if len(g.assets) >= g.maxAssets {
			return true
		}
		return g.maxAssetBytes > 0 && g.assetBytes+newSize > g.maxAssetBytes
	}
	if overLimit() {
		now := g.now()
		for k, v := range g.assets {
			if !now.Before(v.staleUntil) {
				g.assetBytes -= v.size()
				delete(g.assets, k)
			}
		}
		if overLimit() {
			for k, v := range g.assets {
				if !now.Before(v.freshUntil) {
					g.assetBytes -= v.size()
					delete(g.assets, k)
				}
			}
		}
		if overLimit() {
			type keyAge struct {
				key   string
				fresh time.Time
				size  int
			}
			ordered := make([]keyAge, 0, len(g.assets))
			for k, v := range g.assets {
				ordered = append(ordered, keyAge{key: k, fresh: v.freshUntil, size: v.size()})
			}
			sort.Slice(ordered, func(i, j int) bool { return ordered[i].fresh.Before(ordered[j].fresh) })
			targetCount := max(g.maxAssets/2, 1)
			for _, item := range ordered {
				if !overLimit() && len(g.assets) <= targetCount {
					break
				}
				g.assetBytes -= item.size
				delete(g.assets, item.key)
			}
		}
	}
	g.assets[key] = data
	g.assetBytes += newSize
}

func (g *Gateway) fetchAsset(ctx context.Context, server, kind, variant, id string) (assetData, error) {
	query := url.Values{"server": {server}, "type": {kind}, "id": {id}}
	if kind == "url" {
		query.Set("redirect", "1")
		if variant != "" {
			query.Set("quality", variant)
		}
	} else if kind == "lrc" && variant == "json" {
		query.Set("format", "json")
	}
	response, err := g.internal(ctx, "/api?"+query.Encode())
	if err != nil {
		return assetData{}, err
	}
	location := ""
	if rawLoc := response.header.Get("Location"); rawLoc != "" {
		u, err := url.Parse(rawLoc)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			return assetData{}, errors.New("invalid media address")
		}
		location = u.String()
	}
	rawBody := bytes.Clone(response.body.Bytes())
	data := assetData{
		status:      response.status,
		contentType: response.header.Get("Content-Type"),
		location:    location,
		rawBody:     rawBody,
	}
	now := g.now()
	switch kind {
	case "url":
		// Playback URLs are short-lived and signed: cache briefly to absorb
		// browser Range probes and concurrent bursts, but never serve stale entries.
		if (response.status == http.StatusFound || response.status == http.StatusMovedPermanently) && location != "" && g.urlFreshTTL > 0 {
			data.cacheable = true
			data.freshUntil = now.Add(g.urlFreshTTL)
			data.staleUntil = data.freshUntil
		}
	case "lrc":
		if response.status == http.StatusOK && len(rawBody) <= maxCachedAssetBytes {
			data.cacheable = true
			data.etag = makeETag(rawBody)
			if len(rawBody) >= minAssetGzipBytes {
				if gz, err := providerhttp.GzipBytes(rawBody, gzip.BestCompression); err == nil && len(gz) < len(rawBody) {
					data.gzipBody = gz
				}
			}
			data.freshUntil = now.Add(g.assetFreshTTL)
			data.staleUntil = now.Add(g.assetStaleTTL)
		}
	case "pic":
		if (response.status == http.StatusFound || response.status == http.StatusMovedPermanently) && location != "" {
			data.cacheable = true
			data.etag = makeETag([]byte("pic:" + location))
			data.freshUntil = now.Add(g.assetFreshTTL)
			data.staleUntil = now.Add(g.assetStaleTTL)
		}
	}
	return data, nil
}

func writeGatewayError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	providerhttp.WriteJSON(w, r, status, map[string]any{
		"success": false,
		"code":    code,
		"error":   message,
	}, 0)
}

func writeUpstreamError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, context.DeadlineExceeded) {
		writeGatewayError(w, r, http.StatusGatewayTimeout, "UPSTREAM_TIMEOUT", "Music provider timed out")
		return
	}
	writeGatewayError(w, r, http.StatusBadGateway, "UPSTREAM_REQUEST_FAILED", "Music provider unavailable")
}

func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store, private")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	if r.URL.Path == "/health" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write([]byte("ok"))
		}
		return
	}
	w.Header().Add("Vary", "Origin")
	if g.requireSecret {
		secret := sha256.Sum256([]byte(r.Header.Get("X-Music-Origin-Key")))
		if subtle.ConstantTimeCompare(secret[:], g.secret[:]) != 1 {
			writeGatewayError(w, r, http.StatusForbidden, "SITE_GATEWAY_FORBIDDEN", "Forbidden")
			return
		}
	}
	origin := r.Header.Get("Origin")
	if origin != "" {
		_, canonicalOrigin, err := canonicalHTTPSOrigin(origin, false)
		if err != nil || !g.origins[canonicalOrigin] {
			writeGatewayError(w, r, http.StatusForbidden, "SITE_GATEWAY_FORBIDDEN", "Origin not allowed")
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Expose-Headers", "Content-Length, Content-Range, Accept-Ranges, ETag, Retry-After, X-RateLimit-Limit, X-RateLimit-Remaining")
	}
	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "If-None-Match, Range")
		w.Header().Set("Access-Control-Max-Age", "86400")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD, OPTIONS")
		writeGatewayError(w, r, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Method not allowed")
		return
	}
	if g.limiter != nil {
		clientIP := providerhttp.ClientAddress(r, g.clientIPHeader)
		allowed, remaining, retryAfter := g.limiter.allow(clientIP)
		w.Header().Set("X-RateLimit-Limit", strconv.Itoa(g.limiter.limitPerMin))
		w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(remaining))
		if !allowed {
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			writeGatewayError(w, r, http.StatusTooManyRequests, "RATE_LIMITED", "请求过于频繁，请稍后重试")
			return
		}
	}
	if r.URL.Path != "/api" || len(r.URL.RawQuery) > 1024 {
		writeGatewayError(w, r, http.StatusNotFound, "NOT_FOUND", "Not found")
		return
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		writeGatewayError(w, r, http.StatusBadRequest, "INVALID_MUSIC_REQUEST", "Invalid request")
		return
	}
	for key, values := range q {
		allowedKey := key == "server" || key == "type" || key == "id" || (g.allowJSONLyrics && key == "format")
		if !allowedKey || len(values) != 1 {
			writeGatewayError(w, r, http.StatusBadRequest, "INVALID_MUSIC_REQUEST", "Invalid request")
			return
		}
	}
	server, kind, id := q.Get("server"), q.Get("type"), q.Get("id")
	format := q.Get("format")
	if q.Has("format") && (!g.allowJSONLyrics || kind != "lrc" || format != "json") {
		writeGatewayError(w, r, http.StatusBadRequest, "INVALID_MUSIC_REQUEST", "Invalid lyric format parameter")
		return
	}
	if id == "" || len(id) > 256 {
		writeGatewayError(w, r, http.StatusBadRequest, "INVALID_MUSIC_REQUEST", "Invalid request")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if kind == "album" || kind == "playlist" {
		for _, collection := range g.collections {
			if collection.Server == server && collection.Type == kind && collection.ID == id {
				data, err := g.load(ctx, collection)
				if err != nil {
					writeUpstreamError(w, r, err)
					return
				}
				w.Header().Set("Cache-Control", "public, max-age=60, stale-while-revalidate=300")
				if len(data.gzipJSON) > 0 {
					w.Header().Add("Vary", "Accept-Encoding")
				}
				if data.etag != "" {
					w.Header().Set("ETag", data.etag)
					if matchesETag(r.Header.Get("If-None-Match"), data.etag) {
						w.WriteHeader(http.StatusNotModified)
						return
					}
				}
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				if len(data.gzipJSON) > 0 && providerhttp.AcceptsGzip(r) {
					w.Header().Set("Content-Encoding", "gzip")
					w.Header().Set("Content-Length", strconv.Itoa(len(data.gzipJSON)))
					w.WriteHeader(http.StatusOK)
					if r.Method != http.MethodHead {
						_, _ = w.Write(data.gzipJSON)
					}
					return
				}
				w.Header().Set("Content-Length", strconv.Itoa(len(data.rawJSON)))
				w.WriteHeader(http.StatusOK)
				if r.Method != http.MethodHead {
					_, _ = w.Write(data.rawJSON)
				}
				return
			}
		}
		writeGatewayError(w, r, http.StatusForbidden, "SITE_GATEWAY_FORBIDDEN", "Collection not allowed")
		return
	}
	if kind != "url" && kind != "pic" && kind != "lrc" {
		writeGatewayError(w, r, http.StatusBadRequest, "INVALID_MUSIC_REQUEST", "Invalid request")
		return
	}
	permitted, failed := false, false
	variant := ""
	for _, collection := range g.collections {
		if collection.Server != server {
			continue
		}
		data, err := g.load(ctx, collection)
		if err != nil {
			failed = true
			continue
		}
		if data.permitted[kind+":"+id] {
			permitted = true
			if kind == "url" {
				variant = data.urlQuality[id]
			}
			break
		}
	}
	if !permitted {
		if failed {
			writeGatewayError(w, r, http.StatusBadGateway, "UPSTREAM_REQUEST_FAILED", "Music provider unavailable")
		} else {
			writeGatewayError(w, r, http.StatusForbidden, "SITE_GATEWAY_FORBIDDEN", "Media item not allowed")
		}
		return
	}
	if kind == "lrc" && format == "json" {
		variant = "json"
	}
	asset, err := g.loadAsset(ctx, server, kind, variant, id)
	if err != nil {
		if err.Error() == "invalid media address" {
			writeGatewayError(w, r, http.StatusBadGateway, "INVALID_MEDIA_ADDRESS", "Invalid media address")
		} else {
			writeUpstreamError(w, r, err)
		}
		return
	}
	if asset.cacheable {
		if kind == "url" {
			rem := int(asset.freshUntil.Sub(g.now()).Seconds())
			if rem < 1 {
				rem = 1
			} else if rem > 60 {
				rem = 60
			}
			w.Header().Set("Cache-Control", fmt.Sprintf("private, max-age=%d", rem))
		} else {
			w.Header().Set("Cache-Control", fmt.Sprintf("public, max-age=%d, stale-while-revalidate=600", int(g.assetFreshTTL.Seconds())))
			if len(asset.gzipBody) > 0 {
				w.Header().Add("Vary", "Accept-Encoding")
			}
			if asset.etag != "" {
				w.Header().Set("ETag", asset.etag)
				if matchesETag(r.Header.Get("If-None-Match"), asset.etag) {
					w.WriteHeader(http.StatusNotModified)
					return
				}
			}
		}
	}
	if asset.location != "" {
		w.Header().Set("Location", asset.location)
	}
	if asset.contentType != "" {
		w.Header().Set("Content-Type", asset.contentType)
	}
	if len(asset.gzipBody) > 0 && providerhttp.AcceptsGzip(r) {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Length", strconv.Itoa(len(asset.gzipBody)))
		w.WriteHeader(asset.status)
		if r.Method != http.MethodHead {
			_, _ = w.Write(asset.gzipBody)
		}
		return
	}
	if len(asset.rawBody) > 0 {
		w.Header().Set("Content-Length", strconv.Itoa(len(asset.rawBody)))
	}
	w.WriteHeader(asset.status)
	if r.Method != http.MethodHead && len(asset.rawBody) > 0 {
		_, _ = w.Write(asset.rawBody)
	}
}

func makeETag(data []byte) string {
	sum := sha256.Sum256(data)
	return `"` + hex.EncodeToString(sum[:12]) + `"`
}

func matchesETag(header, etag string) bool {
	if header == "" {
		return false
	}
	for part := range strings.SplitSeq(header, ",") {
		tag := strings.TrimSpace(part)
		if tag == "*" || tag == etag || strings.TrimPrefix(tag, "W/") == etag {
			return true
		}
	}
	return false
}
