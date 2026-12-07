package sitegateway

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
)

type managedGateway struct {
	gw     *Gateway
	cfg    Config
	cancel context.CancelFunc
}

// Reloader wraps a live Gateway behind an atomic pointer so the admin UI can
// update origins, collections, quality and rate limits with zero downtime and
// zero lock overhead on the HTTP hot path.
type Reloader struct {
	upstream http.Handler
	token    string
	secret   string

	mu      sync.Mutex
	parent  context.Context
	started bool
	closed  bool
	current atomic.Pointer[managedGateway]
	wg      sync.WaitGroup
}

func NewReloader(upstream http.Handler, token, secret string) (*Reloader, error) {
	if upstream == nil || len(token) < 32 {
		return nil, errors.New("incomplete site gateway configuration")
	}
	if secret != "" && len(secret) < 32 {
		return nil, errors.New("MUSIC_ORIGIN_SECRET must be empty or at least 32 characters")
	}
	return &Reloader{
		upstream: upstream,
		token:    token,
		secret:   secret,
	}, nil
}

// Apply validates cfg, constructs a fresh Gateway, atomically swaps it into
// service, warms its collections in the background (once Start is running),
// and cancels any previous Gateway's background refreshes.
func (r *Reloader) Apply(cfg Config) (Config, error) {
	norm, err := NormalizeConfig(cfg)
	if err != nil {
		return Config{}, err
	}
	gw, err := New(r.upstream, r.token, r.secret, norm)
	if err != nil {
		return Config{}, err
	}

	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return Config{}, errors.New("site gateway reloader is closed")
	}
	next := &managedGateway{gw: gw, cfg: cloneConfig(norm)}
	if r.started {
		gwCtx, cancel := context.WithCancel(r.parent)
		next.cancel = cancel
		gw.BindContext(gwCtx)
		prev := r.current.Swap(next)
		r.wg.Go(func() { gw.Warm(gwCtx) })
		r.mu.Unlock()
		if prev != nil && prev.cancel != nil {
			prev.cancel()
		}
		return cloneConfig(norm), nil
	}
	prev := r.current.Swap(next)
	r.mu.Unlock()
	if prev != nil && prev.cancel != nil {
		prev.cancel()
	}
	return cloneConfig(norm), nil
}

// Clear removes the active Gateway so requests receive 503 until a valid
// configuration is applied again.
func (r *Reloader) Clear() {
	r.mu.Lock()
	prev := r.current.Swap(nil)
	r.mu.Unlock()
	if prev != nil && prev.cancel != nil {
		prev.cancel()
	}
}

// Start binds ctx to background warm/refresh goroutines and blocks until ctx
// is cancelled and every managed Gateway has drained cleanly.
func (r *Reloader) Start(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	r.mu.Lock()
	r.parent = ctx
	r.started = true
	if cur := r.current.Load(); cur != nil && cur.cancel == nil {
		gwCtx, cancel := context.WithCancel(ctx)
		cur.cancel = cancel
		cur.gw.BindContext(gwCtx)
		gw := cur.gw
		r.wg.Go(func() { gw.Warm(gwCtx) })
	}
	r.mu.Unlock()

	<-ctx.Done()

	r.mu.Lock()
	r.closed = true
	cur := r.current.Load()
	r.mu.Unlock()
	if cur != nil && cur.cancel != nil {
		cur.cancel()
	}
	r.wg.Wait()
}

func (r *Reloader) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	if cur := r.current.Load(); cur != nil {
		cur.gw.ServeHTTP(w, req)
		return
	}
	h := w.Header()
	h.Set("Cache-Control", "no-store, private")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	if req.URL.Path == "/health" && (req.Method == http.MethodGet || req.Method == http.MethodHead) {
		w.WriteHeader(http.StatusOK)
		if req.Method != http.MethodHead {
			_, _ = w.Write([]byte("ok"))
		}
		return
	}
	writeGatewayError(w, req, http.StatusServiceUnavailable, "SITE_GATEWAY_UNCONFIGURED", "Site gateway is not configured")
}

func (r *Reloader) RequireSecret() bool { return r.secret != "" }

func (r *Reloader) RateLimitEnabled() bool {
	if cur := r.current.Load(); cur != nil {
		return cur.gw.RateLimitEnabled()
	}
	return false
}

func (r *Reloader) ClientIPHeader() string {
	if cur := r.current.Load(); cur != nil {
		return cur.gw.ClientIPHeader()
	}
	return ""
}

func (r *Reloader) Config() (Config, bool) {
	cur := r.current.Load()
	if cur == nil {
		return Config{}, false
	}
	return cloneConfig(cur.cfg), true
}

func cloneConfig(cfg Config) Config {
	out := cfg
	out.Origins = slices.Clone(cfg.Origins)
	out.Collections = slices.Clone(cfg.Collections)
	if cfg.RateLimit != nil {
		rl := *cfg.RateLimit
		out.RateLimit = &rl
	}
	if cfg.FM != nil {
		fm := *cfg.FM
		fm.Servers = slices.Clone(cfg.FM.Servers)
		out.FM = &fm
	}
	return out
}
