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

	"github.com/nova1751/openmusic-meting-api-go/internal/providerhttp"
)

const (
	defaultCollectionFreshTTL = 15 * time.Minute
	defaultCollectionStaleTTL = 24 * time.Hour
	defaultAssetFreshTTL      = time.Hour
	defaultAssetStaleTTL      = 24 * time.Hour
	defaultMaxAssets          = 512
	maxCachedAssetBytes       = 256 << 10
	minAssetGzipBytes         = 512
)

type Collection struct {
	Server string `json:"server"`
	Type   string `json:"type"`
	ID     string `json:"id"`
}

type Config struct {
	PublicBase  string       `json:"publicBase"`
	Origins     []string     `json:"origins"`
	Collections []Collection `json:"collections"`
}

type collectionData struct {
	items      []map[string]any
	rawJSON    []byte
	gzipJSON   []byte
	etag       string
	permitted  map[string]bool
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

type assetFlight struct {
	done chan struct{}
	data assetData
	err  error
}

type Gateway struct {
	upstream    http.Handler
	token       string
	secret      [32]byte
	base        *url.URL
	origins     map[string]bool
	collections []Collection

	now                func() time.Time
	collectionFreshTTL time.Duration
	collectionStaleTTL time.Duration
	assetFreshTTL      time.Duration
	assetStaleTTL      time.Duration
	maxAssets          int

	mu      sync.RWMutex
	cache   map[string]collectionData
	flights map[string]*flight

	assetMu      sync.RWMutex
	assets       map[string]assetData
	assetFlights map[string]*assetFlight

	bgMu  sync.Mutex
	bgCtx context.Context
	bgWG  sync.WaitGroup
}

func New(upstream http.Handler, token, secret string, cfg Config) (*Gateway, error) {
	base, err := url.Parse(cfg.PublicBase)
	if err != nil || base.Scheme != "https" || base.Host == "" || base.User != nil ||
		base.RawQuery != "" || base.Fragment != "" || (base.Path != "" && base.Path != "/") {
		return nil, errors.New("invalid site gateway public base")
	}
	if upstream == nil || len(token) < 32 || len(secret) < 32 ||
		len(cfg.Origins) == 0 || len(cfg.Collections) == 0 || len(cfg.Collections) > 32 {
		return nil, errors.New("incomplete site gateway configuration")
	}
	g := &Gateway{
		upstream:           upstream,
		token:              token,
		secret:             sha256.Sum256([]byte(secret)),
		base:               base,
		origins:            make(map[string]bool),
		collections:        cfg.Collections,
		now:                time.Now,
		collectionFreshTTL: defaultCollectionFreshTTL,
		collectionStaleTTL: defaultCollectionStaleTTL,
		assetFreshTTL:      defaultAssetFreshTTL,
		assetStaleTTL:      defaultAssetStaleTTL,
		maxAssets:          defaultMaxAssets,
		cache:              make(map[string]collectionData),
		flights:            make(map[string]*flight),
		assets:             make(map[string]assetData),
		assetFlights:       make(map[string]*assetFlight),
		bgCtx:              context.Background(),
	}
	for _, origin := range cfg.Origins {
		u, err := url.Parse(origin)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil ||
			u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
			return nil, errors.New("invalid site gateway origin")
		}
		g.origins[origin] = true
	}
	seen := make(map[string]bool)
	for _, c := range cfg.Collections {
		key := collectionKey(c)
		if (c.Server != "netease" && c.Server != "tencent") ||
			(c.Type != "playlist" && !(c.Server == "netease" && c.Type == "album")) ||
			c.ID == "" || len(c.ID) > 256 || seen[key] {
			return nil, errors.New("invalid site gateway collection")
		}
		seen[key] = true
	}
	return g, nil
}

// Warm preloads all configured collections on startup and waits for any
// background stale-while-revalidate refreshes to finish before returning on ctx cancellation.
func (g *Gateway) Warm(ctx context.Context) {
	g.bgMu.Lock()
	g.bgCtx = ctx
	g.bgMu.Unlock()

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
	g.bgWG.Wait()
}

func (g *Gateway) backgroundCtx() context.Context {
	g.bgMu.Lock()
	ctx := g.bgCtx
	g.bgMu.Unlock()
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

func collectionKey(c Collection) string { return c.Server + ":" + c.Type + ":" + c.ID }

func assetKey(server, kind, id string) string { return server + ":" + kind + ":" + id }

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
	if pending := g.flights[key]; pending != nil {
		g.mu.Unlock()
		select {
		case <-pending.done:
			return pending.data, pending.err
		case <-ctx.Done():
			return collectionData{}, ctx.Err()
		}
	}
	pending := &flight{done: make(chan struct{})}
	g.flights[key] = pending
	g.mu.Unlock()

	data, err := g.loadCollection(ctx, c)
	g.mu.Lock()
	pending.data, pending.err = data, err
	if err == nil {
		g.cache[key] = data
	}
	delete(g.flights, key)
	close(pending.done)
	g.mu.Unlock()
	return data, err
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

	g.bgWG.Add(1)
	go func() {
		defer g.bgWG.Done()
		refreshCtx, cancel := context.WithTimeout(g.backgroundCtx(), 20*time.Second)
		defer cancel()
		data, err := g.loadCollection(refreshCtx, c)
		g.mu.Lock()
		pending.data, pending.err = data, err
		if err == nil {
			g.cache[key] = data
		}
		delete(g.flights, key)
		close(pending.done)
		g.mu.Unlock()
	}()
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
			if parsed.Scheme == g.base.Scheme && parsed.Host == g.base.Host && parsed.Path == "/api" {
				q := parsed.Query()
				id := q.Get("id")
				if q.Get("server") != c.Server || q.Get("type") != kind || id == "" || len(id) > 256 {
					track[kind] = ""
					continue
				}
				allowed[kind+":"+id] = true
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
		items:      filtered,
		rawJSON:    rawJSON,
		gzipJSON:   gzipJSON,
		etag:       etag,
		permitted:  allowed,
		freshUntil: now.Add(g.collectionFreshTTL),
		staleUntil: now.Add(g.collectionStaleTTL),
	}, nil
}

func (g *Gateway) loadAsset(ctx context.Context, server, kind, id string) (assetData, error) {
	key := assetKey(server, kind, id)
	now := g.now()
	g.assetMu.RLock()
	if cached, ok := g.assets[key]; ok {
		if now.Before(cached.freshUntil) {
			g.assetMu.RUnlock()
			return cached, nil
		}
		if now.Before(cached.staleUntil) {
			g.assetMu.RUnlock()
			g.refreshAssetAsync(key, server, kind, id)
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
			g.refreshAssetAsync(key, server, kind, id)
			return cached, nil
		}
	}
	if pending := g.assetFlights[key]; pending != nil {
		g.assetMu.Unlock()
		select {
		case <-pending.done:
			return pending.data, pending.err
		case <-ctx.Done():
			return assetData{}, ctx.Err()
		}
	}
	pending := &assetFlight{done: make(chan struct{})}
	g.assetFlights[key] = pending
	g.assetMu.Unlock()

	data, err := g.fetchAsset(ctx, server, kind, id)
	g.assetMu.Lock()
	pending.data, pending.err = data, err
	if err == nil && data.cacheable {
		g.putAssetLocked(key, data)
	}
	delete(g.assetFlights, key)
	close(pending.done)
	g.assetMu.Unlock()
	return data, err
}

func (g *Gateway) refreshAssetAsync(key, server, kind, id string) {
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

	g.bgWG.Add(1)
	go func() {
		defer g.bgWG.Done()
		refreshCtx, cancel := context.WithTimeout(g.backgroundCtx(), 15*time.Second)
		defer cancel()
		data, err := g.fetchAsset(refreshCtx, server, kind, id)
		g.assetMu.Lock()
		pending.data, pending.err = data, err
		if err == nil && data.cacheable {
			g.putAssetLocked(key, data)
		}
		delete(g.assetFlights, key)
		close(pending.done)
		g.assetMu.Unlock()
	}()
}

// putAssetLocked stores an entry while bounding memory to g.maxAssets entries.
func (g *Gateway) putAssetLocked(key string, data assetData) {
	if _, exists := g.assets[key]; !exists && len(g.assets) >= g.maxAssets {
		now := g.now()
		for k, v := range g.assets {
			if !now.Before(v.staleUntil) {
				delete(g.assets, k)
			}
		}
		if len(g.assets) >= g.maxAssets {
			for k, v := range g.assets {
				if !now.Before(v.freshUntil) {
					delete(g.assets, k)
				}
			}
		}
		if len(g.assets) >= g.maxAssets {
			type keyAge struct {
				key   string
				fresh time.Time
			}
			ordered := make([]keyAge, 0, len(g.assets))
			for k, v := range g.assets {
				ordered = append(ordered, keyAge{key: k, fresh: v.freshUntil})
			}
			sort.Slice(ordered, func(i, j int) bool { return ordered[i].fresh.Before(ordered[j].fresh) })
			evict := max(len(ordered)/2, 1)
			for i := range evict {
				delete(g.assets, ordered[i].key)
			}
		}
	}
	g.assets[key] = data
}

func (g *Gateway) fetchAsset(ctx context.Context, server, kind, id string) (assetData, error) {
	query := url.Values{"server": {server}, "type": {kind}, "id": {id}}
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

func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store, private")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.URL.Path == "/health" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write([]byte("ok"))
		}
		return
	}
	secret := sha256.Sum256([]byte(r.Header.Get("X-Music-Origin-Key")))
	if subtle.ConstantTimeCompare(secret[:], g.secret[:]) != 1 {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	origin := r.Header.Get("Origin")
	if origin != "" {
		if !g.origins[origin] {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Vary", "Origin")
	}
	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.URL.Path != "/api" || len(r.URL.RawQuery) > 1024 {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	for key, values := range q {
		if (key != "server" && key != "type" && key != "id") || len(values) != 1 {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}
	}
	server, kind, id := q.Get("server"), q.Get("type"), q.Get("id")
	if id == "" || len(id) > 256 {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if kind == "album" || kind == "playlist" {
		for _, collection := range g.collections {
			if collection.Server == server && collection.Type == kind && collection.ID == id {
				data, err := g.load(ctx, collection)
				if err != nil {
					http.Error(w, "Music provider unavailable", http.StatusBadGateway)
					return
				}
				w.Header().Set("Cache-Control", "private, no-cache")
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
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	if kind != "url" && kind != "pic" && kind != "lrc" {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	permitted, failed := false, false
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
			break
		}
	}
	if !permitted {
		if failed {
			http.Error(w, "Music provider unavailable", http.StatusBadGateway)
		} else {
			http.Error(w, "Forbidden", http.StatusForbidden)
		}
		return
	}
	if kind == "lrc" || kind == "pic" {
		asset, err := g.loadAsset(ctx, server, kind, id)
		if err != nil {
			if err.Error() == "invalid media address" {
				http.Error(w, "Invalid media address", http.StatusBadGateway)
			} else {
				http.Error(w, "Music provider unavailable", http.StatusBadGateway)
			}
			return
		}
		if asset.cacheable {
			w.Header().Set("Cache-Control", fmt.Sprintf("public, max-age=%d", int(g.assetFreshTTL.Seconds())))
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
		return
	}
	query := url.Values{"server": {server}, "type": {kind}, "id": {id}, "redirect": {"1"}}
	response, err := g.internal(ctx, "/api?"+query.Encode())
	if err != nil {
		http.Error(w, "Music provider unavailable", http.StatusBadGateway)
		return
	}
	if location := response.header.Get("Location"); location != "" {
		u, err := url.Parse(location)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			http.Error(w, "Invalid media address", http.StatusBadGateway)
			return
		}
		w.Header().Set("Location", u.String())
	}
	if contentType := response.header.Get("Content-Type"); contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	w.WriteHeader(response.status)
	if r.Method != http.MethodHead {
		_, _ = w.Write(response.body.Bytes())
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
