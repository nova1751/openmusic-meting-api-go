// Package sitegateway restricts an anonymous website to configured collections.
// It supports both standalone reverse-proxy deployments (with built-in per-IP
// rate limiting) and edge-proxy deployments authenticated via X-Music-Origin-Key.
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
	collectionCacheControl    = "public, max-age=60, stale-while-revalidate=300"
	exposeHeadersValue        = "Content-Length, Content-Range, Accept-Ranges, ETag, Retry-After, X-RateLimit-Limit, X-RateLimit-Remaining"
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

type FMConfig struct {
	Enabled        bool     `json:"enabled"`
	Servers        []string `json:"servers,omitempty"`
	RefreshMinutes int      `json:"refreshMinutes,omitempty"`
	Quality        string   `json:"quality,omitempty"`
}

type Config struct {
	PublicBase      string           `json:"publicBase"`
	Origins         []string         `json:"origins"`
	Collections     []Collection     `json:"collections"`
	DefaultQuality  string           `json:"defaultQuality,omitempty"`
	MaxQuality      string           `json:"maxQuality,omitempty"`
	AllowJSONLyrics bool             `json:"allowJSONLyrics,omitempty"`
	ClientIPHeader  string           `json:"clientIPHeader,omitempty"`
	RateLimit       *RateLimitConfig `json:"rateLimit,omitempty"`
	FM              *FMConfig        `json:"fm,omitempty"`
}

type collectionData struct {
	rawJSON    []byte
	gzipJSON   []byte
	rawLen     string
	gzipLen    string
	etag       string
	permitted  map[string]bool
	urlQuality map[string]string
}

type assetData struct {
	status      int
	contentType string
	location    string
	rawBody     []byte
	gzipBody    []byte
	rawLen      string
	gzipLen     string
	etag        string
	cacheable   bool
	freshUntil  time.Time
}

func (a assetData) size() int {
	return len(a.rawBody) + len(a.gzipBody) + len(a.location) + len(a.contentType) + len(a.etag)
}

type Gateway struct {
	upstream            http.Handler
	token               string
	requireSecret       bool
	secret              [32]byte
	base                *url.URL
	origins             map[string]bool
	collections         []Collection
	collectionByKey     map[string]Collection
	collectionsByServer map[string][]Collection
	defaultQuality      string
	maxQuality          string
	allowJSONLyrics     bool
	clientIPHeader      string
	limiter             *rateLimiter
	limitPerMinStr      string
	assetCacheControl   string

	fmEnabled  bool
	fmServers  map[string]bool
	fmOrder    []string
	fmQuality  string
	fmFreshTTL time.Duration
	fmStaleTTL time.Duration

	now                func() time.Time
	collectionFreshTTL time.Duration
	collectionStaleTTL time.Duration
	assetFreshTTL      time.Duration
	assetStaleTTL      time.Duration
	urlFreshTTL        time.Duration

	collectionsCache *swrCache[collectionData]
	fmCache          *swrCache[collectionData]
	assetsCache      *swrCache[assetData]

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

const (
	DefaultRateLimitPerMinute = defaultRatePerMinute
	DefaultRateLimitBurst     = defaultRateBurst
	MaxRateLimitSetting       = maxRateLimitSetting
	MaxOrigins                = 64
	MaxCollections            = 32
	DefaultFMRefreshMinutes   = 15
	MinFMRefreshMinutes       = 5
	MaxFMRefreshMinutes       = 120
)

// NormalizeConfig validates cfg and returns a canonical copy safe to persist
// or pass to New.
func NormalizeConfig(cfg Config) (Config, error) {
	base, _, err := canonicalHTTPSOrigin(cfg.PublicBase, true)
	if err != nil {
		return Config{}, errors.New("invalid site gateway public base")
	}
	fmEnabled := cfg.FM != nil && cfg.FM.Enabled
	if len(cfg.Origins) == 0 || len(cfg.Origins) > MaxOrigins ||
		len(cfg.Collections) > MaxCollections || (!fmEnabled && len(cfg.Collections) == 0) {
		return Config{}, errors.New("incomplete site gateway configuration")
	}
	clientIPHeader := strings.TrimSpace(cfg.ClientIPHeader)
	if clientIPHeader != "" {
		if !providerhttp.ValidHeaderName(clientIPHeader) {
			return Config{}, errors.New("invalid site gateway clientIPHeader")
		}
		clientIPHeader = http.CanonicalHeaderKey(clientIPHeader)
	}
	var rateLimit *RateLimitConfig
	if cfg.RateLimit != nil {
		if cfg.RateLimit.RequestsPerMinute < 0 || cfg.RateLimit.RequestsPerMinute > maxRateLimitSetting ||
			cfg.RateLimit.Burst < 0 || cfg.RateLimit.Burst > maxRateLimitSetting {
			return Config{}, errors.New("invalid site gateway rateLimit configuration")
		}
		rl := *cfg.RateLimit
		rateLimit = &rl
	}
	origins := make([]string, 0, len(cfg.Origins))
	seenOrigins := make(map[string]bool, len(cfg.Origins))
	for _, origin := range cfg.Origins {
		_, canonical, err := canonicalHTTPSOrigin(origin, false)
		if err != nil {
			return Config{}, errors.New("invalid site gateway origin")
		}
		if !seenOrigins[canonical] {
			seenOrigins[canonical] = true
			origins = append(origins, canonical)
		}
	}
	defaultQuality := strings.ToLower(strings.TrimSpace(cfg.DefaultQuality))
	maxQuality := strings.ToLower(strings.TrimSpace(cfg.MaxQuality))
	if maxQuality != "" {
		if !music.KnownQuality(maxQuality) {
			return Config{}, errors.New("invalid site gateway maxQuality")
		}
		maxQuality = music.NormalizeQuality(maxQuality)
	}
	collections := make([]Collection, len(cfg.Collections))
	seenCollections := make(map[string]bool, len(cfg.Collections))
	for i, c := range cfg.Collections {
		c.Server = strings.ToLower(strings.TrimSpace(c.Server))
		c.Type = strings.ToLower(strings.TrimSpace(c.Type))
		c.ID = strings.TrimSpace(c.ID)
		c.Quality = strings.ToLower(strings.TrimSpace(c.Quality))
		key := collectionKey(c)
		if !music.KnownPlatform(c.Server) ||
			(c.Type != "playlist" && c.Type != "song" && !(c.Server == "netease" && c.Type == "album")) ||
			c.ID == "" || len(c.ID) > 256 || seenCollections[key] {
			return Config{}, errors.New("invalid site gateway collection")
		}
		if c.Quality != "" && !music.ValidQuality(c.Server, c.Quality) {
			return Config{}, errors.New("invalid site gateway collection quality")
		}
		if defaultQuality != "" && !music.ValidQuality(c.Server, defaultQuality) {
			return Config{}, errors.New("invalid site gateway defaultQuality")
		}
		seenCollections[key] = true
		collections[i] = c
	}
	var fmCfg *FMConfig
	if cfg.FM != nil {
		refresh := cfg.FM.RefreshMinutes
		if refresh == 0 {
			refresh = DefaultFMRefreshMinutes
		}
		if refresh < MinFMRefreshMinutes || refresh > MaxFMRefreshMinutes {
			return Config{}, errors.New("invalid site gateway fm refreshMinutes")
		}
		fmQuality := strings.ToLower(strings.TrimSpace(cfg.FM.Quality))
		servers := make([]string, 0, len(cfg.FM.Servers))
		seenServers := make(map[string]bool, len(cfg.FM.Servers))
		for _, rawServer := range cfg.FM.Servers {
			s := strings.ToLower(strings.TrimSpace(rawServer))
			if !music.KnownPlatform(s) {
				return Config{}, errors.New("invalid site gateway fm server")
			}
			if !seenServers[s] {
				seenServers[s] = true
				servers = append(servers, s)
			}
		}
		if cfg.FM.Enabled {
			if len(servers) == 0 {
				return Config{}, errors.New("invalid site gateway fm servers")
			}
			for _, s := range servers {
				if fmQuality != "" {
					if !music.ValidQuality(s, fmQuality) {
						return Config{}, errors.New("invalid site gateway fm quality")
					}
				} else if defaultQuality != "" && !music.ValidQuality(s, defaultQuality) {
					return Config{}, errors.New("invalid site gateway defaultQuality")
				}
			}
		}
		fmCfg = &FMConfig{
			Enabled:        cfg.FM.Enabled,
			Servers:        servers,
			RefreshMinutes: refresh,
			Quality:        fmQuality,
		}
	}
	return Config{
		PublicBase:      base.String(),
		Origins:         origins,
		Collections:     collections,
		DefaultQuality:  defaultQuality,
		MaxQuality:      maxQuality,
		AllowJSONLyrics: cfg.AllowJSONLyrics,
		ClientIPHeader:  clientIPHeader,
		RateLimit:       rateLimit,
		FM:              fmCfg,
	}, nil
}

func New(upstream http.Handler, token, secret string, cfg Config) (*Gateway, error) {
	if upstream == nil || len(token) < 32 {
		return nil, errors.New("incomplete site gateway configuration")
	}
	if secret != "" && len(secret) < 32 {
		return nil, errors.New("MUSIC_ORIGIN_SECRET must be empty or at least 32 characters")
	}
	norm, err := NormalizeConfig(cfg)
	if err != nil {
		return nil, err
	}
	base, _, err := canonicalHTTPSOrigin(norm.PublicBase, true)
	if err != nil {
		return nil, errors.New("invalid site gateway public base")
	}
	byKey := make(map[string]Collection, len(norm.Collections))
	byServer := make(map[string][]Collection, 2)
	for _, c := range norm.Collections {
		byKey[collectionKey(c)] = c
		byServer[c.Server] = append(byServer[c.Server], c)
	}
	g := &Gateway{
		upstream:            upstream,
		token:               token,
		requireSecret:       secret != "",
		base:                base,
		origins:             make(map[string]bool, len(norm.Origins)),
		collections:         norm.Collections,
		collectionByKey:     byKey,
		collectionsByServer: byServer,
		defaultQuality:      norm.DefaultQuality,
		maxQuality:          norm.MaxQuality,
		allowJSONLyrics:     norm.AllowJSONLyrics,
		clientIPHeader:      norm.ClientIPHeader,
		now:                 time.Now,
		collectionFreshTTL:  defaultCollectionFreshTTL,
		collectionStaleTTL:  defaultCollectionStaleTTL,
		assetFreshTTL:       defaultAssetFreshTTL,
		assetStaleTTL:       defaultAssetStaleTTL,
		urlFreshTTL:         defaultURLFreshTTL,
		assetCacheControl:   fmt.Sprintf("public, max-age=%d, stale-while-revalidate=600", int(defaultAssetFreshTTL.Seconds())),
		bgCtx:               context.Background(),
	}
	nowFn := func() time.Time { return g.now() }
	g.collectionsCache = newSWRCache[collectionData](0, 0, nil, nowFn, g.startBackground)
	g.fmCache = newSWRCache[collectionData](0, 0, nil, nowFn, g.startBackground)
	g.assetsCache = newSWRCache[assetData](defaultMaxAssets, defaultMaxAssetBytes, assetData.size, nowFn, g.startBackground)
	if norm.FM != nil && norm.FM.Enabled {
		g.fmEnabled = true
		g.fmServers = make(map[string]bool, len(norm.FM.Servers))
		g.fmOrder = append([]string(nil), norm.FM.Servers...)
		for _, s := range norm.FM.Servers {
			g.fmServers[s] = true
		}
		g.fmQuality = norm.FM.Quality
		g.fmFreshTTL = time.Duration(norm.FM.RefreshMinutes) * time.Minute
		g.fmStaleTTL = g.fmFreshTTL * 2
	}
	if g.requireSecret {
		g.secret = sha256.Sum256([]byte(secret))
	}
	if norm.RateLimit == nil || !norm.RateLimit.Disabled {
		rpm, burst := 0, 0
		if norm.RateLimit != nil {
			rpm, burst = norm.RateLimit.RequestsPerMinute, norm.RateLimit.Burst
		}
		g.limiter = newRateLimiter(rpm, burst, nowFn)
		g.limitPerMinStr = strconv.Itoa(g.limiter.limitPerMin)
	}
	for _, origin := range norm.Origins {
		g.origins[origin] = true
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
	if g.fmEnabled {
		for _, server := range g.fmOrder {
			wg.Go(func() {
				warmCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
				defer cancel()
				_, _ = g.loadFM(warmCtx, server)
			})
		}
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

func (g *Gateway) signedInternalRequest(ctx context.Context, method, target string) (*http.Request, error) {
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
	_, _ = mac.Write([]byte(strings.Join([]string{assertion, method, target, hex.EncodeToString(bodyHash[:])}, "\n")))
	req, err := http.NewRequestWithContext(ctx, method, "http://127.0.0.1"+target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+g.token)
	req.Header.Set("X-OpenMusic-Assertion", assertion)
	req.Header.Set("X-OpenMusic-Signature", base64.RawURLEncoding.EncodeToString(mac.Sum(nil)))
	return req, nil
}

func (g *Gateway) internal(ctx context.Context, target string) (*recorder, error) {
	req, err := g.signedInternalRequest(ctx, http.MethodGet, target)
	if err != nil {
		return nil, err
	}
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

func (g *Gateway) hasServer(server string) bool {
	return len(g.collectionsByServer[server]) > 0 || (g.fmEnabled && g.fmServers[server])
}

type audioProxyWriter struct {
	w           http.ResponseWriter
	origin      string
	wroteHeader bool
}

func (p *audioProxyWriter) Header() http.Header { return p.w.Header() }

func (p *audioProxyWriter) Unwrap() http.ResponseWriter { return p.w }

func (p *audioProxyWriter) sanitizeHeaders() {
	h := p.w.Header()
	if p.origin != "" {
		h.Set("Access-Control-Allow-Origin", p.origin)
		h.Set("Access-Control-Expose-Headers", exposeHeadersValue)
	} else {
		h.Del("Access-Control-Allow-Origin")
		h.Del("Access-Control-Expose-Headers")
	}
	h.Set("Vary", "Origin")
}

func (p *audioProxyWriter) WriteHeader(status int) {
	if p.wroteHeader {
		return
	}
	p.wroteHeader = true
	p.sanitizeHeaders()
	p.w.WriteHeader(status)
}

func (p *audioProxyWriter) Write(data []byte) (int, error) {
	if !p.wroteHeader {
		p.WriteHeader(http.StatusOK)
	}
	return p.w.Write(data)
}

func validQishuiAudioQuery(raw string) bool {
	if raw == "" || len(raw) > 1024 {
		return false
	}
	q, err := url.ParseQuery(raw)
	if err != nil {
		return false
	}
	token := strings.TrimSpace(q.Get("t"))
	if len(token) != 32 {
		return false
	}
	if _, err := hex.DecodeString(token); err != nil {
		return false
	}
	for k := range q {
		switch k {
		case "t", "k", "mime_type":
		default:
			return false
		}
	}
	return true
}

func (g *Gateway) proxyQishuiAudio(w http.ResponseWriter, r *http.Request) {
	if !validQishuiAudioQuery(r.URL.RawQuery) {
		writeGatewayError(w, r, http.StatusBadRequest, "INVALID_MUSIC_REQUEST", "Invalid audio request")
		return
	}
	target := "/audio/qishui?" + r.URL.RawQuery
	req, err := g.signedInternalRequest(r.Context(), r.Method, target)
	if err != nil {
		writeUpstreamError(w, r, err)
		return
	}
	if rng := r.Header.Get("Range"); rng != "" {
		req.Header.Set("Range", rng)
	}
	if inm := r.Header.Get("If-None-Match"); inm != "" {
		req.Header.Set("If-None-Match", inm)
	}
	g.upstream.ServeHTTP(&audioProxyWriter{w: w, origin: r.Header.Get("Origin")}, req)
}

func (g *Gateway) apiURL(server, kind, id string) string {
	u := *g.base
	u.Path = "/api"
	u.RawQuery = url.Values{"server": {server}, "type": {kind}, "id": {id}}.Encode()
	return u.String()
}

func (g *Gateway) load(ctx context.Context, c Collection) (collectionData, error) {
	return g.collectionsCache.load(ctx, collectionKey(c), 20*time.Second, 15*time.Second, func(fetchCtx context.Context) (swrResult[collectionData], error) {
		data, err := g.loadCollection(fetchCtx, c)
		if err != nil {
			return swrResult[collectionData]{}, err
		}
		now := g.now()
		return swrResult[collectionData]{
			value:      data,
			freshUntil: now.Add(g.collectionFreshTTL),
			staleUntil: now.Add(g.collectionStaleTTL),
			cacheable:  true,
		}, nil
	})
}

func (g *Gateway) loadCollection(ctx context.Context, c Collection) (collectionData, error) {
	q := url.Values{"server": {c.Server}, "type": {c.Type}, "id": {c.ID}}
	response, err := g.internal(ctx, "/api?"+q.Encode())
	if err != nil || response.status != http.StatusOK {
		return collectionData{}, errors.New("music collection unavailable")
	}
	effectiveQuality := c.Quality
	if effectiveQuality == "" {
		effectiveQuality = g.defaultQuality
	}
	return g.buildCollectionData(response.body.Bytes(), c.Server, effectiveQuality)
}

func (g *Gateway) loadFM(ctx context.Context, server string) (collectionData, error) {
	return g.fmCache.load(ctx, "fm:"+server, 20*time.Second, 15*time.Second, func(fetchCtx context.Context) (swrResult[collectionData], error) {
		q := url.Values{"server": {server}, "type": {"fm"}}
		response, err := g.internal(fetchCtx, "/api?"+q.Encode())
		if err != nil || response.status != http.StatusOK {
			return swrResult[collectionData]{}, errors.New("music fm unavailable")
		}
		effectiveQuality := g.fmQuality
		if effectiveQuality == "" {
			effectiveQuality = g.defaultQuality
		}
		data, err := g.buildCollectionData(response.body.Bytes(), server, effectiveQuality)
		if err != nil {
			return swrResult[collectionData]{}, err
		}
		now := g.now()
		return swrResult[collectionData]{
			value:      data,
			freshUntil: now.Add(g.fmFreshTTL),
			staleUntil: now.Add(g.fmStaleTTL),
			cacheable:  true,
		}, nil
	})
}

func (g *Gateway) buildCollectionData(body []byte, server, effectiveQuality string) (collectionData, error) {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var tracks []map[string]any
	if decoder.Decode(&tracks) != nil || tracks == nil || len(tracks) > 3000 {
		return collectionData{}, errors.New("invalid music collection")
	}
	allowed := make(map[string]bool)
	urlQuality := make(map[string]string)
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
					value = g.apiURL(server, kind, string(typed))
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
				if q.Get("server") != server || q.Get("type") != kind || id == "" || len(id) > 256 {
					track[kind] = ""
					continue
				}
				allowed[kind+":"+id] = true
				if kind == "url" && effectiveQuality != "" {
					urlQuality[id] = effectiveQuality
				}
				track[kind] = g.apiURL(server, kind, id)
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
	var gzipLen string
	if len(rawJSON) >= 1024 {
		if gz, err := providerhttp.GzipBytes(rawJSON, gzip.BestCompression); err == nil && len(gz) < len(rawJSON) {
			gzipJSON = gz
			gzipLen = strconv.Itoa(len(gz))
		}
	}
	return collectionData{
		rawJSON:    rawJSON,
		gzipJSON:   gzipJSON,
		rawLen:     strconv.Itoa(len(rawJSON)),
		gzipLen:    gzipLen,
		etag:       etag,
		permitted:  allowed,
		urlQuality: urlQuality,
	}, nil
}

func (g *Gateway) loadAsset(ctx context.Context, server, kind, variant, id string, fromFM bool) (assetData, error) {
	cacheVariant := variant
	if fromFM && kind == "url" {
		cacheVariant = "fm:" + variant
	}
	key := assetKey(server, kind, cacheVariant, id)
	return g.assetsCache.load(ctx, key, 15*time.Second, 15*time.Second, func(fetchCtx context.Context) (swrResult[assetData], error) {
		data, freshUntil, staleUntil, err := g.fetchAsset(fetchCtx, server, kind, variant, id, fromFM)
		if err != nil {
			return swrResult[assetData]{}, err
		}
		return swrResult[assetData]{
			value:      data,
			freshUntil: freshUntil,
			staleUntil: staleUntil,
			cacheable:  data.cacheable,
		}, nil
	})
}

func (g *Gateway) fetchAsset(ctx context.Context, server, kind, variant, id string, fromFM bool) (assetData, time.Time, time.Time, error) {
	query := url.Values{"server": {server}, "type": {kind}, "id": {id}}
	if kind == "url" {
		query.Set("redirect", "1")
		if variant != "" {
			query.Set("quality", variant)
		}
		if fromFM {
			query.Set("fm", "1")
		}
	} else if kind == "lrc" && variant == "json" {
		query.Set("format", "json")
	}
	response, err := g.internal(ctx, "/api?"+query.Encode())
	if err != nil {
		return assetData{}, time.Time{}, time.Time{}, err
	}
	location := ""
	if rawLoc := response.header.Get("Location"); rawLoc != "" {
		u, err := url.Parse(rawLoc)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			return assetData{}, time.Time{}, time.Time{}, errors.New("invalid media address")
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
	if len(rawBody) > 0 {
		data.rawLen = strconv.Itoa(len(rawBody))
	}
	now := g.now()
	var freshUntil, staleUntil time.Time
	switch kind {
	case "url":
		// Playback URLs are short-lived and signed: cache briefly to absorb
		// browser Range probes and concurrent bursts, but never serve stale entries.
		if (response.status == http.StatusFound || response.status == http.StatusMovedPermanently) && location != "" && g.urlFreshTTL > 0 {
			data.cacheable = true
			freshUntil = now.Add(g.urlFreshTTL)
			staleUntil = freshUntil
			data.freshUntil = freshUntil
		}
	case "lrc":
		if response.status == http.StatusOK && len(rawBody) <= maxCachedAssetBytes {
			data.cacheable = true
			data.etag = makeETag(rawBody)
			if len(rawBody) >= minAssetGzipBytes {
				if gz, err := providerhttp.GzipBytes(rawBody, gzip.BestCompression); err == nil && len(gz) < len(rawBody) {
					data.gzipBody = gz
					data.gzipLen = strconv.Itoa(len(gz))
				}
			}
			freshUntil = now.Add(g.assetFreshTTL)
			staleUntil = now.Add(g.assetStaleTTL)
		}
	case "pic":
		if (response.status == http.StatusFound || response.status == http.StatusMovedPermanently) && location != "" {
			data.cacheable = true
			data.etag = makeETag([]byte("pic:" + location))
			freshUntil = now.Add(g.assetFreshTTL)
			staleUntil = now.Add(g.assetStaleTTL)
		}
	}
	return data, freshUntil, staleUntil, nil
}

// parseGatewayQuery parses /api query parameters strictly without allocating a map.
func parseGatewayQuery(raw string, allowFormat, allowQuality bool) (server, kind, id, format, quality string, hasFormat, hasQuality, ok bool) {
	if raw == "" {
		return "", "", "", "", "", false, false, false
	}
	var seenServer, seenType, seenID bool
	for part := range strings.SplitSeq(raw, "&") {
		if part == "" {
			continue
		}
		k, v, hasEq := strings.Cut(part, "=")
		if strings.ContainsAny(k, "%+") {
			var err error
			if k, err = url.QueryUnescape(k); err != nil {
				return "", "", "", "", "", false, false, false
			}
		}
		if hasEq && strings.ContainsAny(v, "%+") {
			var err error
			if v, err = url.QueryUnescape(v); err != nil {
				return "", "", "", "", "", false, false, false
			}
		}
		switch k {
		case "server":
			if seenServer {
				return "", "", "", "", "", false, false, false
			}
			seenServer, server = true, v
		case "type":
			if seenType {
				return "", "", "", "", "", false, false, false
			}
			seenType, kind = true, v
		case "id":
			if seenID {
				return "", "", "", "", "", false, false, false
			}
			seenID, id = true, v
		case "format":
			if !allowFormat || hasFormat {
				return "", "", "", "", "", false, false, false
			}
			hasFormat, format = true, v
		case "quality":
			if !allowQuality || hasQuality {
				return "", "", "", "", "", false, false, false
			}
			hasQuality, quality = true, strings.ToLower(strings.TrimSpace(v))
		default:
			return "", "", "", "", "", false, false, false
		}
	}
	return server, kind, id, format, quality, hasFormat, hasQuality, true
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

func (g *Gateway) originAllowed(origin string) bool {
	if g.origins[origin] {
		return true
	}
	_, canonical, err := canonicalHTTPSOrigin(origin, false)
	return err == nil && g.origins[canonical]
}

func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store, private")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	if r.URL.Path == "/health" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write([]byte("ok"))
		}
		return
	}
	h.Set("Vary", "Origin")
	if g.requireSecret {
		secret := sha256.Sum256([]byte(r.Header.Get("X-Music-Origin-Key")))
		if subtle.ConstantTimeCompare(secret[:], g.secret[:]) != 1 {
			writeGatewayError(w, r, http.StatusForbidden, "SITE_GATEWAY_FORBIDDEN", "Forbidden")
			return
		}
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		if !g.originAllowed(origin) {
			writeGatewayError(w, r, http.StatusForbidden, "SITE_GATEWAY_FORBIDDEN", "Origin not allowed")
			return
		}
		h.Set("Access-Control-Allow-Origin", origin)
		h.Set("Access-Control-Expose-Headers", exposeHeadersValue)
	}
	if r.Method == http.MethodOptions {
		h.Set("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
		h.Set("Access-Control-Allow-Headers", "If-None-Match, Range")
		h.Set("Access-Control-Max-Age", "86400")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		h.Set("Allow", "GET, HEAD, OPTIONS")
		writeGatewayError(w, r, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Method not allowed")
		return
	}
	if g.limiter != nil {
		clientIP := providerhttp.ClientAddress(r, g.clientIPHeader)
		allowed, remaining, retryAfter := g.limiter.allow(clientIP)
		h.Set("X-RateLimit-Limit", g.limitPerMinStr)
		h.Set("X-RateLimit-Remaining", strconv.Itoa(remaining))
		if !allowed {
			h.Set("Retry-After", strconv.Itoa(retryAfter))
			writeGatewayError(w, r, http.StatusTooManyRequests, "RATE_LIMITED", "请求过于频繁，请稍后重试")
			return
		}
	}
	if r.URL.Path == "/audio/qishui" && g.hasServer("qishui") {
		g.proxyQishuiAudio(w, r)
		return
	}
	if r.URL.Path != "/api" || len(r.URL.RawQuery) > 1024 {
		writeGatewayError(w, r, http.StatusNotFound, "NOT_FOUND", "Not found")
		return
	}
	server, kind, id, format, quality, hasFormat, hasQuality, ok := parseGatewayQuery(r.URL.RawQuery, g.allowJSONLyrics, g.maxQuality != "")
	if !ok || len(id) > 256 || (kind == "fm" && id != "") || (kind != "fm" && id == "") {
		writeGatewayError(w, r, http.StatusBadRequest, "INVALID_MUSIC_REQUEST", "Invalid request")
		return
	}
	if hasFormat && (!g.allowJSONLyrics || kind != "lrc" || format != "json") {
		writeGatewayError(w, r, http.StatusBadRequest, "INVALID_MUSIC_REQUEST", "Invalid lyric format parameter")
		return
	}
	if hasQuality && (g.maxQuality == "" || kind != "url" || quality == "" || !music.ValidQuality(server, quality)) {
		writeGatewayError(w, r, http.StatusBadRequest, "INVALID_MUSIC_REQUEST", "Invalid quality parameter")
		return
	}
	if kind == "fm" {
		if !g.fmEnabled || !g.fmServers[server] {
			writeGatewayError(w, r, http.StatusForbidden, "SITE_GATEWAY_FORBIDDEN", "FM not allowed")
			return
		}
		data, err := g.loadFM(r.Context(), server)
		if err != nil {
			writeUpstreamError(w, r, err)
			return
		}
		writeCollectionResponse(w, r, data)
		return
	}
	if kind == "album" || kind == "playlist" || kind == "song" {
		collection, exists := g.collectionByKey[server+":"+kind+":"+id]
		if !exists {
			writeGatewayError(w, r, http.StatusForbidden, "SITE_GATEWAY_FORBIDDEN", "Collection not allowed")
			return
		}
		data, err := g.load(r.Context(), collection)
		if err != nil {
			writeUpstreamError(w, r, err)
			return
		}
		writeCollectionResponse(w, r, data)
		return
	}
	if kind != "url" && kind != "pic" && kind != "lrc" {
		writeGatewayError(w, r, http.StatusBadRequest, "INVALID_MUSIC_REQUEST", "Invalid request")
		return
	}
	permitted, failed, fromFM := false, false, false
	variant := ""
	capVariant := g.maxQuality
	permKey := kind + ":" + id
	for _, collection := range g.collectionsByServer[server] {
		data, err := g.load(r.Context(), collection)
		if err != nil {
			failed = true
			continue
		}
		if data.permitted[permKey] {
			if !permitted {
				permitted = true
				if kind == "url" {
					variant = data.urlQuality[id]
				}
			}
			if kind == "url" && hasQuality {
				if q := data.urlQuality[id]; q != "" && music.QualityRank(q) > music.QualityRank(capVariant) {
					capVariant = q
				}
				continue
			}
			break
		}
	}
	if !permitted && g.fmEnabled && g.fmServers[server] {
		data, err := g.loadFM(r.Context(), server)
		if err != nil {
			failed = true
		} else if data.permitted[permKey] {
			permitted = true
			fromFM = true
			if kind == "url" {
				variant = data.urlQuality[id]
				if hasQuality {
					if q := data.urlQuality[id]; q != "" && music.QualityRank(q) > music.QualityRank(capVariant) {
						capVariant = q
					}
				}
			}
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
	if kind == "url" && hasQuality {
		requested := music.NormalizeQuality(quality)
		if !music.QualityWithinCap(requested, capVariant) {
			writeGatewayError(w, r, http.StatusForbidden, "SITE_GATEWAY_FORBIDDEN", "Requested quality not allowed")
			return
		}
		variant = requested
	}
	if kind == "lrc" && format == "json" {
		variant = "json"
	}
	asset, err := g.loadAsset(r.Context(), server, kind, variant, id, fromFM)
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
			h.Set("Cache-Control", "private, max-age="+strconv.Itoa(rem))
		} else {
			h.Set("Cache-Control", g.assetCacheControl)
			if len(asset.gzipBody) > 0 {
				h.Set("Vary", "Origin, Accept-Encoding")
			}
			if asset.etag != "" {
				h.Set("ETag", asset.etag)
				if matchesETag(r.Header.Get("If-None-Match"), asset.etag) {
					w.WriteHeader(http.StatusNotModified)
					return
				}
			}
		}
	}
	if asset.location != "" {
		h.Set("Location", asset.location)
	}
	if asset.contentType != "" {
		h.Set("Content-Type", asset.contentType)
	}
	if len(asset.gzipBody) > 0 && providerhttp.AcceptsGzip(r) {
		h.Set("Content-Encoding", "gzip")
		h.Set("Content-Length", asset.gzipLen)
		w.WriteHeader(asset.status)
		if r.Method != http.MethodHead {
			_, _ = w.Write(asset.gzipBody)
		}
		return
	}
	if asset.rawLen != "" {
		h.Set("Content-Length", asset.rawLen)
	}
	w.WriteHeader(asset.status)
	if r.Method != http.MethodHead && len(asset.rawBody) > 0 {
		_, _ = w.Write(asset.rawBody)
	}
}

func writeCollectionResponse(w http.ResponseWriter, r *http.Request, data collectionData) {
	h := w.Header()
	h.Set("Cache-Control", collectionCacheControl)
	if len(data.gzipJSON) > 0 {
		h.Set("Vary", "Origin, Accept-Encoding")
	}
	if data.etag != "" {
		h.Set("ETag", data.etag)
		if matchesETag(r.Header.Get("If-None-Match"), data.etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	h.Set("Content-Type", "application/json; charset=utf-8")
	if len(data.gzipJSON) > 0 && providerhttp.AcceptsGzip(r) {
		h.Set("Content-Encoding", "gzip")
		h.Set("Content-Length", data.gzipLen)
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(data.gzipJSON)
		}
		return
	}
	h.Set("Content-Length", data.rawLen)
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data.rawJSON)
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
	if header == etag {
		return true
	}
	for part := range strings.SplitSeq(header, ",") {
		tag := strings.TrimSpace(part)
		if tag == "*" || tag == etag || strings.TrimPrefix(tag, "W/") == etag {
			return true
		}
	}
	return false
}
