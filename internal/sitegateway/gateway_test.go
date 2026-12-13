package sitegateway

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	testGWToken  = "site-gateway-upstream-token-32-chars!"
	testGWSecret = "site-gateway-origin-secret-32-chars!!"
)

func newTestRequest(method, target string, acceptGzip bool, ifNoneMatch string) *http.Request {
	req := httptest.NewRequest(method, target, nil)
	req.Header.Set("X-Music-Origin-Key", testGWSecret)
	req.Header.Set("Origin", "https://blog.example")
	if acceptGzip {
		req.Header.Set("Accept-Encoding", "gzip")
	}
	if ifNoneMatch != "" {
		req.Header.Set("If-None-Match", ifNoneMatch)
	}
	return req
}

func TestCollectionPreGzipAndETagNotModified(t *testing.T) {
	var upstreamCalls atomic.Int32
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls.Add(1)
		tracks := make([]map[string]any, 30)
		for i := range tracks {
			id := strconv.Itoa(1000 + i)
			tracks[i] = map[string]any{
				"title":  "Track Number " + id + " With Longer Title For Gzip",
				"author": "Artist " + id,
				"url":    "https://music.example/api?server=netease&type=url&id=" + id,
				"pic":    "https://music.example/api?server=netease&type=pic&id=" + id,
				"lrc":    "https://music.example/api?server=netease&type=lrc&id=" + id,
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(tracks)
	})
	gw, err := New(upstream, testGWToken, testGWSecret, Config{
		PublicBase:  "https://music.example",
		Origins:     []string{"https://blog.example"},
		Collections: []Collection{{Server: "netease", Type: "playlist", ID: "42"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	doReq := func(method string, acceptGzip bool, ifNoneMatch string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		gw.ServeHTTP(w, newTestRequest(method, "/api?server=netease&type=playlist&id=42", acceptGzip, ifNoneMatch))
		return w
	}

	// First request builds cache and returns pre-compressed gzip + ETag.
	first := doReq(http.MethodGet, true, "")
	if first.Code != http.StatusOK || first.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("first: code=%d headers=%v", first.Code, first.Header())
	}
	etag := first.Header().Get("ETag")
	if etag == "" || first.Header().Get("Cache-Control") != "public, max-age=60, stale-while-revalidate=300" {
		t.Fatalf("missing ETag/Cache-Control: %v", first.Header())
	}
	zr, err := gzip.NewReader(bytes.NewReader(first.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(zr)
	_ = zr.Close()
	if err != nil {
		t.Fatal(err)
	}
	var decoded []map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil || len(decoded) != 30 {
		t.Fatalf("decoded=%d err=%v", len(decoded), err)
	}

	// HEAD returns headers + ETag without writing a body.
	head := doReq(http.MethodHead, true, "")
	if head.Code != http.StatusOK || head.Body.Len() != 0 || head.Header().Get("ETag") != etag {
		t.Fatalf("HEAD check: code=%d len=%d headers=%v", head.Code, head.Body.Len(), head.Header())
	}

	// Conditional request with matching ETag returns 304 without body.
	notMod := doReq(http.MethodGet, true, etag)
	if notMod.Code != http.StatusNotModified || notMod.Body.Len() != 0 || notMod.Header().Get("ETag") != etag {
		t.Fatalf("304 check: code=%d len=%d headers=%v", notMod.Code, notMod.Body.Len(), notMod.Header())
	}

	// Weak ETag also matches.
	weakNotMod := doReq(http.MethodGet, false, "W/"+etag)
	if weakNotMod.Code != http.StatusNotModified {
		t.Fatalf("weak ETag check: code=%d", weakNotMod.Code)
	}

	// Plain (non-gzip) clients receive raw JSON without Content-Encoding.
	plain := doReq(http.MethodGet, false, "")
	if plain.Code != http.StatusOK || plain.Header().Get("Content-Encoding") != "" || !bytes.Equal(plain.Body.Bytes(), raw) {
		t.Fatalf("plain check: code=%d headers=%v", plain.Code, plain.Header())
	}

	// Concurrent cache reads are race-free and reuse the single upstream load.
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			res := doReq(http.MethodGet, true, "")
			if res.Code != http.StatusOK || res.Header().Get("Content-Encoding") != "gzip" {
				t.Errorf("concurrent read failed: %d", res.Code)
			}
		})
	}
	wg.Wait()
	if upstreamCalls.Load() != 1 {
		t.Fatalf("expected 1 upstream call, got %d", upstreamCalls.Load())
	}
}

func TestCollectionWarmAndStaleWhileRevalidate(t *testing.T) {
	var (
		version       atomic.Int32
		failNext      atomic.Bool
		releaseSecond = make(chan struct{})
		secondStarted = make(chan struct{})
	)
	version.Store(1)

	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failNext.Load() {
			http.Error(w, "upstream outage", http.StatusBadGateway)
			return
		}
		v := version.Load()
		if v == 2 {
			select {
			case <-secondStarted:
			default:
				close(secondStarted)
			}
			<-releaseSecond
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"title": "Playlist Version " + strconv.Itoa(int(v)),
			"url":   "https://music.example/api?server=netease&type=url&id=1",
			"pic":   "https://music.example/api?server=netease&type=pic&id=1",
			"lrc":   "https://music.example/api?server=netease&type=lrc&id=1",
		}})
	})

	gw, err := New(upstream, testGWToken, testGWSecret, Config{
		PublicBase:  "https://music.example",
		Origins:     []string{"https://blog.example"},
		Collections: []Collection{{Server: "netease", Type: "playlist", ID: "42"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	var clockMu sync.Mutex
	currentTime := time.Unix(1_800_000_000, 0)
	gw.now = func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return currentTime
	}
	advance := func(d time.Duration) {
		clockMu.Lock()
		currentTime = currentTime.Add(d)
		clockMu.Unlock()
	}

	warmCtx, cancelWarm := context.WithCancel(context.Background())
	warmDone := make(chan struct{})
	go func() {
		gw.Warm(warmCtx)
		close(warmDone)
	}()

	// Wait until Warm has preloaded v1 into the cache.
	deadline := time.Now().Add(3 * time.Second)
	for {
		if gw.collectionsCache.has("netease:playlist:42") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Warm did not preload collection")
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Advance past freshTTL (still inside staleTTL) and trigger SWR.
	version.Store(2)
	advance(defaultCollectionFreshTTL + time.Minute)

	// Request returns stale v1 immediately without waiting on releaseSecond!
	w1 := httptest.NewRecorder()
	gw.ServeHTTP(w1, newTestRequest(http.MethodGet, "/api?server=netease&type=playlist&id=42", false, ""))
	if w1.Code != http.StatusOK || !strings.Contains(w1.Body.String(), "Playlist Version 1") {
		t.Fatalf("expected immediate stale v1, got code=%d body=%s", w1.Code, w1.Body.String())
	}
	etag1 := w1.Header().Get("ETag")

	// Wait for background SWR refresh to start, then release it.
	select {
	case <-secondStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("background SWR refresh did not start")
	}
	close(releaseSecond)

	// Wait until cache flips to v2.
	deadline = time.Now().Add(3 * time.Second)
	for {
		w2 := httptest.NewRecorder()
		gw.ServeHTTP(w2, newTestRequest(http.MethodGet, "/api?server=netease&type=playlist&id=42", false, ""))
		if strings.Contains(w2.Body.String(), "Playlist Version 2") {
			if w2.Header().Get("ETag") == etag1 {
				t.Fatalf("expected new ETag after refresh, got same %s", etag1)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("SWR cache did not update to v2")
		}
		time.Sleep(10 * time.Millisecond)
	}

	// If upstream fails during the next SWR cycle, stale v2 keeps serving cleanly.
	failNext.Store(true)
	advance(defaultCollectionFreshTTL + time.Minute)
	w3 := httptest.NewRecorder()
	gw.ServeHTTP(w3, newTestRequest(http.MethodGet, "/api?server=netease&type=playlist&id=42", false, ""))
	if w3.Code != http.StatusOK || !strings.Contains(w3.Body.String(), "Playlist Version 2") {
		t.Fatalf("expected stale fallback during outage, got code=%d body=%s", w3.Code, w3.Body.String())
	}

	cancelWarm()
	<-warmDone
}

func TestAssetCachingForLyricsAndCoversWhileKeepingURLUncached(t *testing.T) {
	var lrcCalls, picCalls, urlCalls atomic.Int32
	longLyrics := strings.Repeat("[00:10.00]Lyrics line repeated so gzip shrinks it cleanly\n", 25)

	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch q.Get("type") {
		case "playlist":
			tracks := make([]map[string]any, 6)
			for i := range tracks {
				id := strconv.Itoa(i + 1)
				tracks[i] = map[string]any{
					"title": "Song " + id,
					"url":   "https://music.example/api?server=netease&type=url&id=" + id,
					"pic":   "https://music.example/api?server=netease&type=pic&id=" + id,
					"lrc":   "https://music.example/api?server=netease&type=lrc&id=" + id,
				}
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(tracks)
		case "lrc":
			lrcCalls.Add(1)
			time.Sleep(15 * time.Millisecond)
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = io.WriteString(w, longLyrics+"#"+q.Get("id"))
		case "pic":
			picCalls.Add(1)
			http.Redirect(w, r, "https://p.example/cover/"+q.Get("id")+".jpg", http.StatusFound)
		case "url":
			n := urlCalls.Add(1)
			http.Redirect(w, r, "https://cdn.example/audio/"+q.Get("id")+"?sig="+strconv.Itoa(int(n)), http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	})

	gw, err := New(upstream, testGWToken, testGWSecret, Config{
		PublicBase:  "https://music.example",
		Origins:     []string{"https://blog.example"},
		Collections: []Collection{{Server: "netease", Type: "playlist", ID: "42"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	gw.assetsCache.setMaxEntries(3)

	// 1. Concurrent lrc calls deduplicate via singleflight, gzip-compress, and emit ETag + public Cache-Control.
	var wg sync.WaitGroup
	etags := make([]string, 8)
	for i := range 8 {
		wg.Go(func() {
			w := httptest.NewRecorder()
			gw.ServeHTTP(w, newTestRequest(http.MethodGet, "/api?server=netease&type=lrc&id=1", true, ""))
			if w.Code != http.StatusOK || w.Header().Get("Content-Encoding") != "gzip" ||
				w.Header().Get("Cache-Control") != "public, max-age=3600, stale-while-revalidate=600" {
				t.Errorf("lrc call %d: code=%d headers=%v", i, w.Code, w.Header())
			}
			etags[i] = w.Header().Get("ETag")
		})
	}
	wg.Wait()
	if lrcCalls.Load() != 1 || etags[0] == "" {
		t.Fatalf("expected 1 deduplicated lrc upstream call and ETag, got calls=%d etag=%q", lrcCalls.Load(), etags[0])
	}

	// Conditional lrc request returns 304 without body.
	lrc304 := httptest.NewRecorder()
	gw.ServeHTTP(lrc304, newTestRequest(http.MethodGet, "/api?server=netease&type=lrc&id=1", true, etags[0]))
	if lrc304.Code != http.StatusNotModified || lrc304.Body.Len() != 0 {
		t.Fatalf("lrc 304: code=%d len=%d", lrc304.Code, lrc304.Body.Len())
	}

	// 2. Cover redirect (pic) is cached and supports ETag / 304.
	pic1 := httptest.NewRecorder()
	gw.ServeHTTP(pic1, newTestRequest(http.MethodGet, "/api?server=netease&type=pic&id=1", false, ""))
	pic2 := httptest.NewRecorder()
	gw.ServeHTTP(pic2, newTestRequest(http.MethodGet, "/api?server=netease&type=pic&id=1", false, ""))
	if pic1.Code != http.StatusFound || pic2.Code != http.StatusFound || picCalls.Load() != 1 {
		t.Fatalf("pic caching failed: codes=%d,%d calls=%d", pic1.Code, pic2.Code, picCalls.Load())
	}
	picETag := pic1.Header().Get("ETag")
	if picETag == "" || pic1.Header().Get("Cache-Control") != "public, max-age=3600, stale-while-revalidate=600" {
		t.Fatalf("pic headers: %v", pic1.Header())
	}
	pic304 := httptest.NewRecorder()
	gw.ServeHTTP(pic304, newTestRequest(http.MethodGet, "/api?server=netease&type=pic&id=1", false, picETag))
	if pic304.Code != http.StatusNotModified {
		t.Fatalf("pic 304: code=%d", pic304.Code)
	}

	// 3. Playback URLs use short private caching inside urlFreshTTL (tested in detail below).
	url1 := httptest.NewRecorder()
	gw.ServeHTTP(url1, newTestRequest(http.MethodGet, "/api?server=netease&type=url&id=1", false, ""))
	url2 := httptest.NewRecorder()
	gw.ServeHTTP(url2, newTestRequest(http.MethodGet, "/api?server=netease&type=url&id=1", false, ""))
	if urlCalls.Load() != 1 || url1.Code != http.StatusFound || url2.Code != http.StatusFound ||
		url1.Header().Get("Location") != url2.Header().Get("Location") ||
		!strings.HasPrefix(url1.Header().Get("Cache-Control"), "private, max-age=") {
		t.Fatalf("url short cache mismatch: calls=%d loc1=%q loc2=%q cc=%q",
			urlCalls.Load(), url1.Header().Get("Location"), url2.Header().Get("Location"), url1.Header().Get("Cache-Control"))
	}

	// 4. Asset cache respects maxAssets bound across distinct items.
	for id := 2; id <= 6; id++ {
		w := httptest.NewRecorder()
		gw.ServeHTTP(w, newTestRequest(http.MethodGet, "/api?server=netease&type=lrc&id="+strconv.Itoa(id), false, ""))
		if w.Code != http.StatusOK {
			t.Fatalf("lrc %d: %d", id, w.Code)
		}
	}
	if size := gw.assetsCache.count(); size > 3 {
		t.Fatalf("asset cache exceeded bound: size=%d max=3", size)
	}
}

func TestGatewayCORSVaryCanonicalOriginAndSingleflightIsolation(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var upstreamCalls atomic.Int32
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls.Add(1)
		select {
		case <-started:
		default:
			close(started)
		}
		<-release
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"url": "https://music.example/api?server=netease&type=url&id=1",
			"pic": "https://music.example/api?server=netease&type=pic&id=1",
			"lrc": "https://music.example/api?server=netease&type=lrc&id=1",
		}})
	})
	gw, err := New(upstream, testGWToken, testGWSecret, Config{
		PublicBase:  "https://MUSIC.EXAMPLE:443/",
		Origins:     []string{"https://BLOG.EXAMPLE:443"},
		Collections: []Collection{{Server: "netease", Type: "playlist", ID: "1"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	bgCtx, cancelBg := context.WithCancel(context.Background())
	defer cancelBg()
	gw.BindContext(bgCtx)

	// Caller 1 cancels mid-flight; Caller 2 waiting on the same flight must still succeed.
	ctx1, cancel1 := context.WithCancel(context.Background())
	req1 := httptest.NewRequest(http.MethodGet, "/api?server=netease&type=playlist&id=1", nil).WithContext(ctx1)
	req1.Header.Set("X-Music-Origin-Key", testGWSecret)
	req2 := httptest.NewRequest(http.MethodGet, "/api?server=netease&type=playlist&id=1", nil)
	req2.Header.Set("X-Music-Origin-Key", testGWSecret)
	req2.Header.Set("Origin", "https://blog.example")

	w1, w2 := httptest.NewRecorder(), httptest.NewRecorder()
	var wg sync.WaitGroup
	wg.Go(func() { gw.ServeHTTP(w1, req1) })
	<-started
	wg.Go(func() { gw.ServeHTTP(w2, req2) })
	time.Sleep(25 * time.Millisecond)
	cancel1()
	close(release)
	wg.Wait()

	if w2.Code != http.StatusOK || upstreamCalls.Load() != 1 {
		t.Fatalf("caller 2 poisoned or duplicated: code=%d calls=%d", w2.Code, upstreamCalls.Load())
	}
	if w2.Header().Get("Access-Control-Allow-Origin") != "https://blog.example" {
		t.Fatalf("canonical origin check failed: %v", w2.Header())
	}
	// Requests without Origin must still include Vary: Origin to prevent CORS cache poisoning.
	noOrigin := httptest.NewRecorder()
	reqNoOrigin := httptest.NewRequest(http.MethodGet, "/api?server=netease&type=playlist&id=1", nil)
	reqNoOrigin.Header.Set("X-Music-Origin-Key", testGWSecret)
	gw.ServeHTTP(noOrigin, reqNoOrigin)
	if !strings.Contains(strings.Join(noOrigin.Header().Values("Vary"), ","), "Origin") {
		t.Fatalf("missing Vary: Origin without Origin header: %v", noOrigin.Header())
	}
	if noOrigin.Header().Get("X-Frame-Options") != "DENY" || noOrigin.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("missing gateway security headers: %v", noOrigin.Header())
	}
}

func TestPlaybackURLShortCacheSingleflightStrictExpiryAndQuality(t *testing.T) {
	var urlCalls atomic.Int32
	var seenQuality []string
	var mu sync.Mutex
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch q.Get("type") {
		case "playlist":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"url": "https://music.example/api?server=netease&type=url&id=101",
				"pic": "https://music.example/api?server=netease&type=pic&id=101",
				"lrc": "https://music.example/api?server=netease&type=lrc&id=101",
			}, {
				"url": "https://music.example/api?server=netease&type=url&id=102",
				"pic": "https://music.example/api?server=netease&type=pic&id=102",
				"lrc": "https://music.example/api?server=netease&type=lrc&id=102",
			}})
		case "url":
			mu.Lock()
			seenQuality = append(seenQuality, q.Get("quality"))
			mu.Unlock()
			if q.Get("id") == "102" {
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(http.StatusForbidden)
				_, _ = io.WriteString(w, `{"success":false,"code":"MUSIC_URL_UNAVAILABLE","error":"forbidden"}`)
				return
			}
			n := urlCalls.Add(1)
			time.Sleep(15 * time.Millisecond)
			http.Redirect(w, r, "https://cdn.example/track.mp3?n="+strconv.Itoa(int(n)), http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	})
	gw, err := New(upstream, testGWToken, "", Config{
		PublicBase:     "https://music.example",
		Origins:        []string{"https://blog.example"},
		DefaultQuality: "exhigh",
		Collections:    []Collection{{Server: "netease", Type: "playlist", ID: "42", Quality: "lossless"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var clockMu sync.Mutex
	now := time.Unix(1_800_000_000, 0)
	gw.now = func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		clockMu.Lock()
		now = now.Add(d)
		clockMu.Unlock()
	}

	req := func(target string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, target, nil)
		r.Header.Set("Origin", "https://blog.example")
		w := httptest.NewRecorder()
		gw.ServeHTTP(w, r)
		return w
	}

	// Concurrent URL requests coalesce via singleflight and forward collection quality override.
	var wg sync.WaitGroup
	locs := make([]string, 8)
	for i := range 8 {
		wg.Go(func() {
			w := req("/api?server=netease&type=url&id=101")
			if w.Code != http.StatusFound || w.Header().Get("Cache-Control") != "private, max-age=60" {
				t.Errorf("url %d: code=%d cc=%q body=%s", i, w.Code, w.Header().Get("Cache-Control"), w.Body.String())
			}
			locs[i] = w.Header().Get("Location")
		})
	}
	wg.Wait()
	if urlCalls.Load() != 1 || locs[0] == "" {
		t.Fatalf("expected 1 singleflight url call, got %d (%q)", urlCalls.Load(), locs[0])
	}
	mu.Lock()
	if len(seenQuality) != 1 || seenQuality[0] != "lossless" {
		t.Fatalf("expected quality=lossless, got %v", seenQuality)
	}
	mu.Unlock()

	// Advancing past urlFreshTTL MUST NOT serve stale playback URLs.
	advance(defaultURLFreshTTL + time.Second)
	fresh := req("/api?server=netease&type=url&id=101")
	if fresh.Code != http.StatusFound || fresh.Header().Get("Location") == locs[0] || urlCalls.Load() != 2 {
		t.Fatalf("expected fresh URL after expiry: code=%d loc=%q calls=%d", fresh.Code, fresh.Header().Get("Location"), urlCalls.Load())
	}

	// Upstream 403 error responses are never cached and keep no-store.
	errResp1 := req("/api?server=netease&type=url&id=102")
	errResp2 := req("/api?server=netease&type=url&id=102")
	if errResp1.Code != http.StatusForbidden || errResp1.Header().Get("Cache-Control") != "no-store, private" || errResp2.Code != http.StatusForbidden {
		t.Fatalf("expected uncached 403 passthrough: code1=%d cc=%q", errResp1.Code, errResp1.Header().Get("Cache-Control"))
	}
}

func TestDirectModeRateLimitCORSJSONLyricsAndErrors(t *testing.T) {
	if _, err := New(http.NotFoundHandler(), testGWToken, "too-short-secret", Config{
		PublicBase:  "https://music.example",
		Origins:     []string{"https://blog.example"},
		Collections: []Collection{{Server: "netease", Type: "playlist", ID: "42"}},
	}); err == nil {
		t.Fatal("expected weak non-empty secret to be rejected")
	}

	var lrcPlainCalls, lrcJSONCalls atomic.Int32
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch q.Get("type") {
		case "playlist":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"url": "https://music.example/api?server=netease&type=url&id=1",
				"pic": "https://music.example/api?server=netease&type=pic&id=1",
				"lrc": "https://music.example/api?server=netease&type=lrc&id=1",
			}})
		case "lrc":
			if q.Get("format") == "json" {
				lrcJSONCalls.Add(1)
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				_, _ = io.WriteString(w, `{"version":1,"lyric":"[00:01.00]hello"}`)
				return
			}
			lrcPlainCalls.Add(1)
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = io.WriteString(w, "[00:01.00]hello")
		default:
			http.NotFound(w, r)
		}
	})

	gw, err := New(upstream, testGWToken, "", Config{
		PublicBase:      "https://music.example",
		Origins:         []string{"https://blog.example"},
		AllowJSONLyrics: true,
		ClientIPHeader:  "X-Real-IP",
		RateLimit:       &RateLimitConfig{RequestsPerMinute: 60, Burst: 2},
		Collections:     []Collection{{Server: "netease", Type: "playlist", ID: "42"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	now := time.Unix(1_800_000_000, 0)
	gw.now = func() time.Time { return now }

	// Preflight CORS headers without X-Music-Origin-Key in direct mode.
	optReq := httptest.NewRequest(http.MethodOptions, "/api", nil)
	optReq.Header.Set("Origin", "https://blog.example")
	optRec := httptest.NewRecorder()
	gw.ServeHTTP(optRec, optReq)
	if optRec.Code != http.StatusNoContent ||
		optRec.Header().Get("Access-Control-Max-Age") != "86400" ||
		!strings.Contains(optRec.Header().Get("Access-Control-Expose-Headers"), "Retry-After") {
		t.Fatalf("preflight CORS mismatch: code=%d headers=%v", optRec.Code, optRec.Header())
	}

	// Disallowed Origin yields structured JSON error, not text/plain.
	badOriginReq := httptest.NewRequest(http.MethodGet, "/api?server=netease&type=playlist&id=42", nil)
	badOriginReq.Header.Set("Origin", "https://evil.example")
	badOriginRec := httptest.NewRecorder()
	gw.ServeHTTP(badOriginRec, badOriginReq)
	if badOriginRec.Code != http.StatusForbidden ||
		!strings.HasPrefix(badOriginRec.Header().Get("Content-Type"), "application/json") ||
		!strings.Contains(badOriginRec.Body.String(), `"SITE_GATEWAY_FORBIDDEN"`) {
		t.Fatalf("expected JSON 403 error, got %d %v %s", badOriginRec.Code, badOriginRec.Header(), badOriginRec.Body.String())
	}

	// Plain and JSON lyrics cache in distinct slots and enforce strict validation.
	for _, tc := range []struct {
		target string
		want   int
		calls  *atomic.Int32
	}{
		{"/api?server=netease&type=lrc&id=1", http.StatusOK, &lrcPlainCalls},
		{"/api?server=netease&type=lrc&id=1&format=json", http.StatusOK, &lrcJSONCalls},
	} {
		r := httptest.NewRequest(http.MethodGet, tc.target, nil)
		r.Header.Set("X-Real-IP", "198.51.100.10")
		w := httptest.NewRecorder()
		gw.ServeHTTP(w, r)
		if w.Code != tc.want || tc.calls.Load() != 1 {
			t.Fatalf("%s: code=%d calls=%d body=%s", tc.target, w.Code, tc.calls.Load(), w.Body.String())
		}
	}

	// 3rd request from same X-Real-IP exceeds Burst=2 -> 429 RATE_LIMITED with Retry-After,
	// while a different IP succeeds immediately.
	r3 := httptest.NewRequest(http.MethodGet, "/api?server=netease&type=lrc&id=1", nil)
	r3.Header.Set("X-Real-IP", "198.51.100.10")
	w3 := httptest.NewRecorder()
	gw.ServeHTTP(w3, r3)
	if w3.Code != http.StatusTooManyRequests || w3.Header().Get("Retry-After") == "" ||
		!strings.Contains(w3.Body.String(), `"RATE_LIMITED"`) {
		t.Fatalf("expected 429 rate limit, got %d headers=%v body=%s", w3.Code, w3.Header(), w3.Body.String())
	}

	rOtherIP := httptest.NewRequest(http.MethodGet, "/api?server=netease&type=lrc&id=1", nil)
	rOtherIP.Header.Set("X-Real-IP", "203.0.113.55")
	wOther := httptest.NewRecorder()
	gw.ServeHTTP(wOther, rOtherIP)
	if wOther.Code != http.StatusOK || wOther.Header().Get("X-RateLimit-Limit") != "60" {
		t.Fatalf("expected separate IP to succeed, got %d headers=%v", wOther.Code, wOther.Header())
	}

	// format=json on non-lrc type is rejected with 400 JSON.
	badFormat := httptest.NewRequest(http.MethodGet, "/api?server=netease&type=pic&id=1&format=json", nil)
	badFormat.Header.Set("X-Real-IP", "203.0.113.56")
	wBadFormat := httptest.NewRecorder()
	gw.ServeHTTP(wBadFormat, badFormat)
	if wBadFormat.Code != http.StatusBadRequest || !strings.Contains(wBadFormat.Body.String(), `"INVALID_MUSIC_REQUEST"`) {
		t.Fatalf("expected 400 on format for pic, got %d %s", wBadFormat.Code, wBadFormat.Body.String())
	}
}

func TestClientQualitySelectionAndCap(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch q.Get("type") {
		case "playlist":
			w.Header().Set("Content-Type", "application/json")
			server := q.Get("server")
			id := "101"
			if server == "tencent" {
				id = "qq1"
			}
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"url": "https://music.example/api?server=" + server + "&type=url&id=" + id,
				"pic": "https://music.example/api?server=" + server + "&type=pic&id=" + id,
				"lrc": "https://music.example/api?server=" + server + "&type=lrc&id=" + id,
			}})
		case "url":
			mu.Lock()
			seen = append(seen, q.Get("server")+":"+q.Get("id")+":"+q.Get("quality"))
			mu.Unlock()
			http.Redirect(w, r, "https://cdn.example/"+q.Get("server")+"/"+q.Get("id")+"/"+q.Get("quality"), http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	})

	// Disabled when MaxQuality is empty: ?quality= is rejected with 400.
	lockedGW, err := New(upstream, testGWToken, "", Config{
		PublicBase:     "https://music.example",
		Origins:        []string{"https://blog.example"},
		DefaultQuality: "exhigh",
		Collections:    []Collection{{Server: "netease", Type: "playlist", ID: "42"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	wLocked := httptest.NewRecorder()
	rLocked := httptest.NewRequest(http.MethodGet, "/api?server=netease&type=url&id=101&quality=lossless", nil)
	rLocked.Header.Set("Origin", "https://blog.example")
	lockedGW.ServeHTTP(wLocked, rLocked)
	if wLocked.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when maxQuality unset, got %d %s", wLocked.Code, wLocked.Body.String())
	}

	// Enabled with DefaultQuality=exhigh and MaxQuality=hires across netease + tencent.
	gw, err := New(upstream, testGWToken, "", Config{
		PublicBase:     "https://music.example",
		Origins:        []string{"https://blog.example"},
		DefaultQuality: "exhigh",
		MaxQuality:     "hires",
		Collections: []Collection{
			{Server: "netease", Type: "playlist", ID: "42"},
			{Server: "tencent", Type: "playlist", ID: "99"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	req := func(target string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, target, nil)
		r.Header.Set("Origin", "https://blog.example")
		w := httptest.NewRecorder()
		gw.ServeHTTP(w, r)
		return w
	}

	// Default (no quality param) -> exhigh.
	if w := req("/api?server=netease&type=url&id=101"); w.Code != http.StatusFound || w.Header().Get("Location") != "https://cdn.example/netease/101/exhigh" {
		t.Fatalf("default quality: code=%d loc=%q", w.Code, w.Header().Get("Location"))
	}
	// Lossless and Hi-Res within cap -> separate cached redirects.
	if w := req("/api?server=netease&type=url&id=101&quality=lossless"); w.Code != http.StatusFound || w.Header().Get("Location") != "https://cdn.example/netease/101/lossless" {
		t.Fatalf("lossless: code=%d loc=%q", w.Code, w.Header().Get("Location"))
	}
	if w := req("/api?server=netease&type=url&id=101&quality=flac"); w.Code != http.StatusFound || w.Header().Get("Location") != "https://cdn.example/netease/101/lossless" {
		t.Fatalf("flac alias should hit lossless cache: code=%d loc=%q", w.Code, w.Header().Get("Location"))
	}
	if w := req("/api?server=netease&type=url&id=101&quality=hires"); w.Code != http.StatusFound || w.Header().Get("Location") != "https://cdn.example/netease/101/hires" {
		t.Fatalf("hires: code=%d loc=%q", w.Code, w.Header().Get("Location"))
	}
	// Above cap (jymaster / dolby) -> 403 SITE_GATEWAY_FORBIDDEN.
	if w := req("/api?server=netease&type=url&id=101&quality=jymaster"); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"SITE_GATEWAY_FORBIDDEN"`) {
		t.Fatalf("jymaster should be 403, got %d %s", w.Code, w.Body.String())
	}
	// Tencent allows lossless under hires cap, rejects unsupported hires with 400, rejects master with 403.
	if w := req("/api?server=tencent&type=url&id=qq1&quality=lossless"); w.Code != http.StatusFound || w.Header().Get("Location") != "https://cdn.example/tencent/qq1/lossless" {
		t.Fatalf("tencent lossless: code=%d loc=%q", w.Code, w.Header().Get("Location"))
	}
	if w := req("/api?server=tencent&type=url&id=qq1&quality=hires"); w.Code != http.StatusBadRequest {
		t.Fatalf("tencent hires should be 400, got %d %s", w.Code, w.Body.String())
	}
	if w := req("/api?server=tencent&type=url&id=qq1&quality=master"); w.Code != http.StatusForbidden {
		t.Fatalf("tencent master should be 403, got %d %s", w.Code, w.Body.String())
	}
	// quality on non-url types -> 400.
	if w := req("/api?server=netease&type=playlist&id=42&quality=lossless"); w.Code != http.StatusBadRequest {
		t.Fatalf("playlist quality should be 400, got %d %s", w.Code, w.Body.String())
	}
	// Verify alias "flac" coalesced with cached "lossless" (only 4 upstream URL calls total: exhigh, lossless, hires, tencent lossless).
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 4 {
		t.Fatalf("expected 4 distinct upstream URL fetches, got %d: %v", len(seen), seen)
	}
}
