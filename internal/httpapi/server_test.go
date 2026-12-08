package httpapi

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nova1751/openmusic-meting-api-go/internal/auth"
	"github.com/nova1751/openmusic-meting-api-go/internal/music"
)

const testToken = "any-test-token-at-least-32-characters"

type lookupFunc func(context.Context, music.Request) (music.Result, error)

func (f lookupFunc) Lookup(ctx context.Context, req music.Request) (music.Result, error) {
	return f(ctx, req)
}

func options(lookup lookupFunc) Options {
	base, _ := url.Parse("https://music.example/meting")
	return Options{Verifier: auth.New(testToken, false),
		Sources: map[string]Source{"netease": {Provider: lookup, Accounts: music.NewAccountPool(nil)}}, PublicBase: base, Timeout: time.Second,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func request(t *testing.T, server http.Handler, method, target, body string, token bool) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if token {
		req.Header.Set("Authorization", "Bearer "+testToken)
	}
	recorder := httptest.NewRecorder()
	server.ServeHTTP(recorder, req)
	return recorder
}

func TestNativeSearchAndLinkContract(t *testing.T) {
	app := New(options(func(_ context.Context, req music.Request) (music.Result, error) {
		if req.ID != "海 阔&天空" || req.Page.Offset != 15 || req.Page.Limit != 5 || !req.Page.Explicit {
			t.Fatalf("unexpected request: %+v", req)
		}
		return music.Result{Items: []music.Item{{
			Title: "海阔天空", URL: json.RawMessage(`123`),
			Pic: json.RawMessage(`"https://p.example/cover"`), Lyric: json.RawMessage(`123`),
		}}}, nil
	}))
	path := "/api?type=search&id=" + url.QueryEscape("海 阔&天空") + "&page=3&offset=15&limit=5&quality=flac"
	got := request(t, app, http.MethodGet, path, "", true)
	if got.Code != 200 || got.Header().Get("Cache-Control") != "no-store, private" {
		t.Fatalf("%d %v %s", got.Code, got.Header(), got.Body.String())
	}
	var items []struct{ URL, Pic, LRC string }
	if err := json.Unmarshal(got.Body.Bytes(), &items); err != nil || len(items) != 1 {
		t.Fatalf("items: %s", got.Body)
	}
	link, err := url.Parse(items[0].URL)
	if err != nil || link.Path != "/meting/api" || link.Host != "music.example" ||
		link.Query().Get("id") != "123" || link.Query().Get("redirect") != "1" || link.Query().Get("quality") != "flac" ||
		items[0].Pic != "https://p.example/cover" || !strings.Contains(items[0].LRC, "type=lrc") {
		t.Fatalf("links: %+v", items[0])
	}
}

func TestRejectionsPrecedeProvider(t *testing.T) {
	app := New(options(func(_ context.Context, req music.Request) (music.Result, error) {
		t.Fatal("provider reached")
		return music.Result{}, nil
	}))
	for _, tc := range []struct {
		method, path, body string
		token              bool
		status             int
		code               string
	}{
		{http.MethodGet, "/api?type=search&limit=0", "", false, 401, "OPENMUSIC_AUTH_REQUIRED"},
		{http.MethodGet, "/api?type=search&limit=0", "", true, 400, "分页参数"},
		{http.MethodGet, "/api?type=dj&limit=100&page=9007199254740991", "", true, 400, "分页参数"},
		{http.MethodGet, "/api?type=dj&limit=100&offset=9007199254740991", "", true, 400, "分页参数"},
		{http.MethodGet, "/api?type=url", "", true, 503, "MUSIC_ACCOUNT_UNAVAILABLE"},
		{http.MethodGet, "/api?server=tencent&type=search", "", true, 501, "PLATFORM_NOT_CONFIGURED"},
		{http.MethodGet, "/admin/openmusic?server=netease&type=song&id=1", "", true, 400, "MUSIC_COOKIE_REQUIRED"},
		{http.MethodPost, "/admin/fm", strings.Repeat(" ", (1<<20)+1), true, 413, "REQUEST_BODY_TOO_LARGE"},
		{http.MethodPost, "/admin/fm", strings.Repeat(" ", (1<<20)+1), false, 401, "OPENMUSIC_AUTH_REQUIRED"},
	} {
		t.Run(tc.method+tc.path+tc.code, func(t *testing.T) {
			got := request(t, app, tc.method, tc.path, tc.body, tc.token)
			if got.Code != tc.status || !strings.Contains(got.Body.String(), tc.code) ||
				got.Header().Get("Cache-Control") != "no-store, private" {
				t.Fatalf("%d %v %s", got.Code, got.Header(), got.Body)
			}
		})
	}
}

func TestMergeLRC(t *testing.T) {
	got := mergeLRC("[00:02.05]来\n[00:01.001]归", "[00:02.050]come\n[00:01.005]later")
	if got != "[00:01.001]归\n[00:02.050]来 (come)" {
		t.Fatal(got)
	}

	// Millisecond-less [mm:ss], colon [mm:ss:xx], duplicate timestamps, stray \r, and multi-tag lines.
	raw := "[00:10]keep falling\r\n[01:13]line one\n[01:13]line two\n[01:20:50][02:00]chorus"
	trans := "[by:author]\n[00:10]不停跌落\n[01:13]第一句\n[01:13]第二句\n[01:20.5]副歌"
	merged := mergeLRC(raw, trans)
	want := strings.Join([]string{
		"[00:10.000]keep falling (不停跌落)",
		"[01:13.000]line one (第一句)",
		"[01:13.000]line two (第二句)",
		"[01:20.500]chorus (副歌)",
		"[02:00.000]chorus",
	}, "\n")
	if merged != want {
		t.Fatalf("merged mismatch:\ngot:\n%s\nwant:\n%s", merged, want)
	}

	// Even without translation, [mm:ss] timestamps are normalized for players like APlayer.
	if norm := mergeLRC("[00:10]solo\r", ""); norm != "[00:10.000]solo" {
		t.Fatalf("normalized solo = %q", norm)
	}
	// Untimed lyrics are preserved intact (with BOM and \r cleaned).
	if plain := mergeLRC("\uFEFF纯音乐，请欣赏\r\n", ""); plain != "纯音乐，请欣赏\n" {
		t.Fatalf("untimed lyrics = %q", plain)
	}

	// NetEase JSON credit lines, UTF-8 BOM, [offset:], and QQ "//" placeholder translations.
	richRaw := strings.Join([]string{
		"\uFEFF[offset:+500]",
		`{"t":0,"c":[{"tx":"作词: "},{"tx":"测试作者"}]}`,
		`{"t":0,"c":[]}`,
		"[00:01.500]Intro",
		"[00:05.500]I'm fine",
	}, "\n")
	richTrans := "[00:01.000]//\n[00:05.000]我很好"
	richWant := strings.Join([]string{
		"[00:00.000]作词: 测试作者",
		"[00:01.000]Intro",
		"[00:05.000]I'm fine (我很好)",
	}, "\n")
	if gotRich := mergeLRC(richRaw, richTrans); gotRich != richWant {
		t.Fatalf("rich merge mismatch:\ngot:\n%s\nwant:\n%s", gotRich, richWant)
	}
}

func TestQishuiRoomFMExcludesPreviouslyPlayedTracks(t *testing.T) {
	cfg := options(nil)
	calls := 0
	cfg.Sources["qishui"] = Source{Provider: lookupFunc(func(_ context.Context, req music.Request) (music.Result, error) {
		calls++
		if req.Platform != "qishui" || req.Cookie != "sessionid=fixture" || req.Type != "fm" || req.ID != "explore" {
			t.Fatalf("unexpected request: %+v", req)
		}
		id := "123"
		if calls == 2 {
			id = "456"
		}
		return music.Result{Items: []music.Item{{ID: id}}}, nil
	})}
	got := request(t, New(cfg), http.MethodPost, "/admin/fm", `{"platform":"qishui","mode":"explore","cookie":"sessionid=fixture","excludeIds":[123]}`, true)
	if got.Code != 200 || calls != 2 || !strings.Contains(got.Body.String(), `"id":"456"`) || strings.Contains(got.Body.String(), `"id":"123"`) {
		t.Fatalf("unexpected filtered response: %d, %d calls, %s", got.Code, calls, got.Body)
	}
}

func TestLargeJSONResponseUsesGzipWhenAccepted(t *testing.T) {
	items := make([]music.Item, 25)
	for i := range items {
		items[i] = music.Item{
			Title:  "Track Title Example That Compresses Well",
			Author: "Artist Name",
			URL:    json.RawMessage(`"1001"`),
			Pic:    json.RawMessage(`"https://p.example/cover"`),
			Lyric:  json.RawMessage(`"1001"`),
		}
	}
	app := New(options(func(_ context.Context, _ music.Request) (music.Result, error) {
		return music.Result{Items: items}, nil
	}))
	req := httptest.NewRequest(http.MethodGet, "/api?type=search&id=test", nil)
	req.Header.Set("Authorization", "Bearer "+testToken)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)
	if w.Code != http.StatusOK || w.Header().Get("Content-Encoding") != "gzip" || w.Header().Get("Vary") != "Accept-Encoding" {
		t.Fatalf("expected gzipped JSON response, got code=%d headers=%v", w.Code, w.Header())
	}
	zr, err := gzip.NewReader(bytes.NewReader(w.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := io.ReadAll(zr)
	_ = zr.Close()
	if err != nil {
		t.Fatal(err)
	}
	var got []map[string]any
	if err := json.Unmarshal(decoded, &got); err != nil || len(got) != 25 {
		t.Fatalf("decoded items: len=%d err=%v", len(got), err)
	}
}

func TestLoudnessCacheAvoidsDuplicateProbes(t *testing.T) {
	probes := 0
	loudnessSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		probes++
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"loudness":{"gain":-4.25,"peak":0.92}}`)
	}))
	defer loudnessSrv.Close()

	cfg := options(func(_ context.Context, req music.Request) (music.Result, error) {
		return music.Result{Link: music.Link{URL: "https://media.example/track.mp3"}}, nil
	})
	cfg.Sources["netease"] = Source{
		Provider: cfg.Sources["netease"].Provider,
		Accounts: music.NewAccountPool([]music.Account{{Cookie: "MUSIC_U=test", Membership: music.VIP}}),
	}
	cfg.LoudnessURL = func() string { return loudnessSrv.URL }
	cfg.LoudnessClient = loudnessSrv.Client()
	app := New(cfg)

	for i := range 2 {
		res := request(t, app, http.MethodGet, "/api?type=url&id=999", "", true)
		if res.Code != http.StatusOK {
			t.Fatalf("call %d: status=%d body=%s", i, res.Code, res.Body.String())
		}
		if !strings.Contains(res.Body.String(), `"gain":-4.25`) {
			t.Fatalf("call %d: missing loudness in %s", i, res.Body.String())
		}
	}
	if probes != 1 {
		t.Fatalf("expected 1 loudness probe across 2 requests, got %d", probes)
	}
}

func TestCORSHeadersPlainLRCGzipAndSkipLoudness(t *testing.T) {
	var loudnessProbes int
	loudnessSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		loudnessProbes++
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"loudness":{"gain":-3.0,"peak":0.9}}`)
	}))
	defer loudnessSrv.Close()

	longLyric := strings.TrimSuffix(strings.Repeat("[00:10.000]Lyric line for gzip compression\n", 20), "\n")
	cfg := options(func(_ context.Context, req music.Request) (music.Result, error) {
		if req.Type == "lrc" {
			return music.Result{Lyrics: music.Lyrics{Lyric: longLyric}}, nil
		}
		return music.Result{Link: music.Link{URL: "https://media.example/track.mp3"}}, nil
	})
	cfg.Sources["netease"] = Source{
		Provider: cfg.Sources["netease"].Provider,
		Accounts: music.NewAccountPool([]music.Account{{Cookie: "MUSIC_U=test", Membership: music.VIP}}),
	}
	cfg.LoudnessURL = func() string { return loudnessSrv.URL }
	cfg.LoudnessClient = loudnessSrv.Client()
	app := New(cfg)

	// 1. Preflight OPTIONS includes Max-Age and Expose-Headers.
	opt := httptest.NewRequest(http.MethodOptions, "/api", nil)
	optRec := httptest.NewRecorder()
	app.ServeHTTP(optRec, opt)
	if optRec.Code != http.StatusNoContent ||
		optRec.Header().Get("Access-Control-Max-Age") != "86400" ||
		!strings.Contains(optRec.Header().Get("Access-Control-Expose-Headers"), "X-Qishui-Cache") {
		t.Fatalf("unexpected CORS headers: %d %v", optRec.Code, optRec.Header())
	}

	// 2. Plain LRC >= 512B gzips when client accepts gzip, and HEAD suppresses body.
	lrcReq := httptest.NewRequest(http.MethodGet, "/api?type=lrc&id=1", nil)
	lrcReq.Header.Set("Authorization", "Bearer "+testToken)
	lrcReq.Header.Set("Accept-Encoding", "gzip")
	lrcRec := httptest.NewRecorder()
	app.ServeHTTP(lrcRec, lrcReq)
	if lrcRec.Code != http.StatusOK || lrcRec.Header().Get("Content-Encoding") != "gzip" ||
		lrcRec.Header().Get("Vary") != "Accept-Encoding" {
		t.Fatalf("expected gzipped LRC, got %d %v", lrcRec.Code, lrcRec.Header())
	}
	zr, err := gzip.NewReader(bytes.NewReader(lrcRec.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := io.ReadAll(zr)
	_ = zr.Close()
	if err != nil || string(decoded) != longLyric {
		t.Fatalf("decoded LRC mismatch: err=%v len=%d", err, len(decoded))
	}

	headReq := httptest.NewRequest(http.MethodHead, "/api?type=lrc&id=1", nil)
	headReq.Header.Set("Authorization", "Bearer "+testToken)
	headReq.Header.Set("Accept-Encoding", "gzip")
	headRec := httptest.NewRecorder()
	app.ServeHTTP(headRec, headReq)
	if headRec.Code != http.StatusOK || headRec.Body.Len() != 0 {
		t.Fatalf("expected empty HEAD body, got %d len=%d", headRec.Code, headRec.Body.Len())
	}

	// 3. ?loudness=0 skips external loudness probe.
	urlRes := request(t, app, http.MethodGet, "/api?type=url&id=1&loudness=0", "", true)
	if urlRes.Code != http.StatusOK || loudnessProbes != 0 {
		t.Fatalf("expected loudness=0 to skip probes: code=%d probes=%d", urlRes.Code, loudnessProbes)
	}
}

func TestReadThroughCacheCoalescesPublicLookupsAndSkipsPrivateOrEphemeral(t *testing.T) {
	var catalogCalls, urlCalls, fmCalls, cookieCalls, failCalls atomic.Int32
	cfg := options(func(_ context.Context, req music.Request) (music.Result, error) {
		if req.Cookie == "MUSIC_U=private" {
			cookieCalls.Add(1)
			return music.Result{Items: []music.Item{{Title: "Private", URL: json.RawMessage(`"1"`)}}}, nil
		}
		switch req.Type {
		case "playlist":
			if req.ID == "fail" {
				failCalls.Add(1)
				return music.Result{}, music.ErrAccountInvalid
			}
			catalogCalls.Add(1)
			time.Sleep(15 * time.Millisecond)
			return music.Result{Items: []music.Item{{Title: "Cached Song", URL: json.RawMessage(`"100"`), Pic: json.RawMessage(`"100"`), Lyric: json.RawMessage(`"100"`)}}}, nil
		case "url":
			n := urlCalls.Add(1)
			return music.Result{Link: music.Link{URL: "https://media.example/track-" + strconv.Itoa(int(n)) + ".mp3"}}, nil
		case "fm":
			fmCalls.Add(1)
			return music.Result{Items: []music.Item{{Title: "FM"}}}, nil
		default:
			return music.Result{}, nil
		}
	})
	cfg.Sources["netease"] = Source{
		Provider: cfg.Sources["netease"].Provider,
		Accounts: music.NewAccountPool([]music.Account{{Cookie: "MUSIC_U=pool", Membership: music.VIP}}),
	}
	app := New(cfg)
	var clockMu sync.Mutex
	now := time.Unix(1_800_000_000, 0)
	app.cache.now = func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	}

	// 1. Concurrent identical public playlist calls coalesce via singleflight -> 1 upstream call.
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			res := request(t, app, http.MethodGet, "/api?server=netease&type=playlist&id=42", "", true)
			if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"Cached Song"`) {
				t.Errorf("unexpected response: %d %s", res.Code, res.Body.String())
			}
		})
	}
	wg.Wait()
	if catalogCalls.Load() != 1 {
		t.Fatalf("expected 1 singleflight catalog call, got %d", catalogCalls.Load())
	}

	// 2. Subsequent call hits cache without touching upstream.
	hit := request(t, app, http.MethodGet, "/api?server=netease&type=playlist&id=42", "", true)
	if hit.Code != http.StatusOK || catalogCalls.Load() != 1 {
		t.Fatalf("expected cache hit, calls=%d code=%d", catalogCalls.Load(), hit.Code)
	}

	// 3. Advancing past catalogCacheTTL expires entry and fetches fresh data.
	clockMu.Lock()
	now = now.Add(catalogCacheTTL + time.Second)
	clockMu.Unlock()
	fresh := request(t, app, http.MethodGet, "/api?server=netease&type=playlist&id=42", "", true)
	if fresh.Code != http.StatusOK || catalogCalls.Load() != 2 {
		t.Fatalf("expected fresh fetch after expiry, calls=%d code=%d", catalogCalls.Load(), fresh.Code)
	}

	// 3b. Account generation bump immediately invalidates cached entries without waiting for TTL.
	var acctGen atomic.Uint64
	acctGen.Store(1)
	app.AccountsVersion = acctGen.Load
	v1 := request(t, app, http.MethodGet, "/api?server=netease&type=playlist&id=42", "", true)
	if v1.Code != http.StatusOK || catalogCalls.Load() != 3 {
		t.Fatalf("expected fresh fetch on version 1, calls=%d code=%d", catalogCalls.Load(), v1.Code)
	}
	acctGen.Store(2)
	v2 := request(t, app, http.MethodGet, "/api?server=netease&type=playlist&id=42", "", true)
	if v2.Code != http.StatusOK || catalogCalls.Load() != 4 {
		t.Fatalf("expected immediate invalidation on version 2, calls=%d code=%d", catalogCalls.Load(), v2.Code)
	}

	// 4. type=url, type=fm, X-OpenMusic-Cookie, and upstream errors are NEVER cached.
	for range 2 {
		if res := request(t, app, http.MethodGet, "/api?type=url&id=100", "", true); res.Code != 200 {
			t.Fatalf("url status=%d", res.Code)
		}
		if res := request(t, app, http.MethodGet, "/api?type=fm&id=1", "", true); res.Code != 200 {
			t.Fatalf("fm status=%d", res.Code)
		}
		req := httptest.NewRequest(http.MethodGet, "/api?server=netease&type=playlist&id=42", nil)
		req.Header.Set("Authorization", "Bearer "+testToken)
		req.Header.Set("X-OpenMusic-Cookie", "MUSIC_U=private")
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("cookie playlist status=%d", rec.Code)
		}
		if res := request(t, app, http.MethodGet, "/api?server=netease&type=playlist&id=fail", "", true); res.Code != 422 {
			t.Fatalf("fail playlist status=%d", res.Code)
		}
	}
	if urlCalls.Load() != 2 || fmCalls.Load() != 2 || cookieCalls.Load() != 2 || failCalls.Load() != 2 {
		t.Fatalf("uncacheable paths were cached: url=%d fm=%d cookie=%d fail=%d",
			urlCalls.Load(), fmCalls.Load(), cookieCalls.Load(), failCalls.Load())
	}
}
