package qishui

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/nova1751/openmusic-meting-api-go/internal/music"
	"github.com/nova1751/openmusic-meting-api-go/internal/providerhttp"
)

const (
	maxAudio       = 128 << 20
	maxMemoryCache = 32 << 20
	maxDiskCache   = 512 << 20
	tokenTTL       = 30 * time.Minute
	cacheTTL       = 6 * time.Hour
)

var errAudioBusy = errors.New("audio proxy is busy")

type playToken struct {
	target, auth, mime string
	expires            time.Time
}

type audioEntry struct {
	cachedAt    string
	data        []byte
	contentType string
	last        time.Time
}

type loading struct {
	done  chan struct{}
	entry audioEntry
	err   error
}

type Audio struct {
	disk       *diskCache
	client     *http.Client
	ctx        context.Context
	cancel     context.CancelFunc
	wg         sync.WaitGroup
	mu         sync.Mutex
	closed     bool
	tokens     map[string]playToken
	cache      map[[sha1.Size]byte]audioEntry
	inflight   map[[sha1.Size]byte]*loading
	cacheBytes int
	slots      chan struct{}
}

func NewAudio(httpClient *http.Client) *Audio {
	client := *httpClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	ctx, cancel := context.WithCancel(context.Background())
	return &Audio{
		client:   &client,
		ctx:      ctx,
		cancel:   cancel,
		tokens:   make(map[string]playToken),
		cache:    make(map[[sha1.Size]byte]audioEntry),
		inflight: make(map[[sha1.Size]byte]*loading),
		slots:    make(chan struct{}, 2),
	}
}

// Close cancels any in-flight upstream audio downloads and waits for them to finish.
func (a *Audio) Close() {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return
	}
	a.closed = true
	a.mu.Unlock()
	a.cancel()
	a.wg.Wait()
}

func validMediaURL(value string) bool {
	u, err := url.Parse(value)
	return err == nil && len(value) < 8192 && u.Scheme == "https" && u.User == nil && u.Port() == "" && u.Fragment == "" &&
		strings.HasSuffix(strings.ToLower(u.Hostname()), ".douyinvod.com")
}

func contentKey(p playToken) [sha1.Size]byte {
	return sha1.Sum([]byte(p.target + "\n" + p.auth))
}

func (a *Audio) Issue(link music.Link) (url.Values, error) {
	if !validMediaURL(link.URL) || len(link.PlayAuth) > 4096 {
		return nil, errors.New("unsupported Qishui audio source")
	}
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(raw[:])
	now := time.Now()
	entry := playToken{target: link.URL, auth: link.PlayAuth, mime: link.MediaType, expires: now.Add(tokenTTL)}
	a.mu.Lock()
	defer a.mu.Unlock()
	var oldestName string
	for name, current := range a.tokens {
		if !current.expires.After(now) {
			delete(a.tokens, name)
			continue
		}
		if oldestName == "" || current.expires.Before(a.tokens[oldestName].expires) {
			oldestName = name
		}
	}
	if len(a.tokens) >= 1000 {
		delete(a.tokens, oldestName)
	}
	a.tokens[token] = entry
	key := contentKey(entry)
	params := url.Values{"t": {token}, "k": {hex.EncodeToString(key[:])}}
	if link.MediaType != "" {
		params.Set("mime_type", link.MediaType)
	}
	return params, nil
}

func (a *Audio) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.URL.Query().Get("t"))
	if token == "" {
		audioError(w, http.StatusBadRequest, "missing qishui play token")
		return
	}
	a.mu.Lock()
	entry, found := a.tokens[token]
	if found && !entry.expires.After(time.Now()) {
		delete(a.tokens, token)
		found = false
	}
	a.mu.Unlock()
	if !found || !validMediaURL(entry.target) {
		audioError(w, http.StatusForbidden, "qishui play token expired")
		return
	}
	if strings.EqualFold(r.URL.Query().Get("mode"), "source") {
		kind := entry.mime
		if kind == "" {
			kind = "audio/mp4"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"url": entry.target, "auth": entry.auth, "mimeType": kind})
		return
	}
	key := contentKey(entry)
	w.Header().Set("ETag", `"`+hex.EncodeToString(key[:])+`"`)
	w.Header().Set("Cache-Control", "private, max-age=1800")
	if r.Header.Get("If-None-Match") == w.Header().Get("ETag") {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	// Stream cached disk tracks directly without occupying download slots or Go heap.
	if file, modTime, mime, hit := a.disk.open(key); hit {
		defer file.Close()
		w.Header().Set("Content-Type", mime)
		w.Header().Set("X-Accel-Buffering", "no")
		w.Header().Set("X-Qishui-Cache", "disk")
		_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
		http.ServeContent(w, r, "", modTime, file)
		return
	}
	audio, err := a.load(r.Context(), key, entry)
	if err != nil {
		w.Header().Del("ETag")
		switch {
		case errors.Is(err, errAudioBusy):
			audioError(w, http.StatusServiceUnavailable, "qishui audio proxy busy")
		case errors.Is(err, context.DeadlineExceeded):
			audioError(w, http.StatusGatewayTimeout, "qishui audio timed out")
		default:
			audioError(w, http.StatusBadGateway, "qishui audio unavailable")
		}
		return
	}
	w.Header().Set("Content-Type", audio.contentType)
	w.Header().Set("X-Accel-Buffering", "no")
	w.Header().Set("X-Qishui-Cache", audio.cachedAt)
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(audio.data))
}

func audioError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Cache-Control", "no-store, private")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}

func (a *Audio) load(ctx context.Context, key [sha1.Size]byte, entry playToken) (audioEntry, error) {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return audioEntry{}, context.Canceled
	}
	now := time.Now()
	if cached, ok := a.cache[key]; ok {
		if now.Sub(cached.last) < cacheTTL {
			cached.last = now
			a.cache[key] = cached
			cached.cachedAt = "memory"
			a.mu.Unlock()
			return cached, nil
		}
		a.cacheBytes -= len(cached.data)
		delete(a.cache, key)
	}
	work, found := a.inflight[key]
	if !found {
		select {
		case a.slots <- struct{}{}:
			work = &loading{done: make(chan struct{})}
			a.inflight[key] = work
			a.wg.Add(1)
			go a.fetch(key, entry, work)
		default:
			a.mu.Unlock()
			return audioEntry{}, errAudioBusy
		}
	}
	a.mu.Unlock()
	select {
	case <-work.done:
		return work.entry, work.err
	case <-ctx.Done():
		return audioEntry{}, ctx.Err()
	}
}

func (a *Audio) fetch(key [sha1.Size]byte, entry playToken, work *loading) {
	defer a.wg.Done()
	defer func() { <-a.slots }()
	ctx, cancel := context.WithTimeout(a.ctx, 60*time.Second)
	defer cancel()
	data, mime, err := a.download(ctx, entry)
	if err == nil {
		a.disk.write(key, data)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	defer close(work.done)
	delete(a.inflight, key)
	work.err = err
	if err != nil {
		return
	}
	work.entry = audioEntry{data: data, contentType: mime, last: time.Now(), cachedAt: "miss"}
	// When disk caching is active, avoid duplicating multi-megabyte audio files in Go heap.
	if a.disk != nil || len(data) > maxMemoryCache {
		return
	}
	for a.cacheBytes+len(data) > maxMemoryCache && len(a.cache) > 0 {
		var oldest [sha1.Size]byte
		var before time.Time
		for candidate, value := range a.cache {
			if before.IsZero() || value.last.Before(before) {
				oldest, before = candidate, value.last
			}
		}
		a.cacheBytes -= len(a.cache[oldest].data)
		delete(a.cache, oldest)
	}
	a.cache[key] = work.entry
	a.cacheBytes += len(data)
}

func (a *Audio) download(ctx context.Context, entry playToken) ([]byte, string, error) {
	get, err := http.NewRequestWithContext(ctx, http.MethodGet, entry.target, nil)
	if err != nil {
		return nil, "", err
	}
	get.Header.Set("Referer", "https://www.qishui.com/")
	get.Header.Set("User-Agent", webAgent)
	res, err := a.client.Do(get)
	if err != nil {
		return nil, "", err
	}
	if res.StatusCode != http.StatusOK || res.ContentLength > maxAudio {
		if res.ContentLength <= maxAudio {
			providerhttp.DrainAndClose(res.Body)
		} else {
			_ = res.Body.Close()
		}
		return nil, "", errors.New("qishui source request failed")
	}
	defer res.Body.Close()
	data, err := readBounded(res.Body, res.ContentLength, maxAudio)
	if err != nil {
		return nil, "", err
	}
	return decryptAudio(data, entry.auth)
}

func readBounded(r io.Reader, contentLength, limit int64) ([]byte, error) {
	var buf bytes.Buffer
	if contentLength > 0 && contentLength <= limit {
		buf.Grow(int(contentLength) + bytes.MinRead)
	}
	n, err := buf.ReadFrom(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if n > limit {
		return nil, errors.New("qishui audio exceeds size limit")
	}
	return buf.Bytes(), nil
}
