package sitegateway

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestSharedPublicFMPoolCoalescesAndRestrictsTracks(t *testing.T) {
	var fmFetches atomic.Int32
	var sawFMPlayFlag atomic.Bool
	var sawQuality atomic.Value

	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch q.Get("type") {
		case "fm":
			fmFetches.Add(1)
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			_, _ = w.Write([]byte(`[
				{"name":"FM Track 1","url":"https://music.example.com/api?server=netease&type=url&id=501&fm=1","lrc":"https://music.example.com/api?server=netease&type=lrc&id=501"}
			]`))
		case "url":
			if q.Get("fm") == "1" {
				sawFMPlayFlag.Store(true)
			}
			sawQuality.Store(q.Get("quality"))
			w.Header().Set("Location", "https://cdn.example.com/fm-501.mp3")
			w.WriteHeader(http.StatusFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	// Disabled by default: FM returns 403.
	gwDisabled, err := New(upstream, testGWToken, "", Config{
		PublicBase:  "https://music.example.com",
		Origins:     []string{"https://blog.example.com"},
		Collections: []Collection{{Server: "netease", Type: "playlist", ID: "1"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	reqDisabled := httptest.NewRequest(http.MethodGet, "/api?server=netease&type=fm", nil)
	reqDisabled.Header.Set("Origin", "https://blog.example.com")
	recDisabled := httptest.NewRecorder()
	gwDisabled.ServeHTTP(recDisabled, reqDisabled)
	if recDisabled.Code != http.StatusForbidden {
		t.Fatalf("disabled FM status = %d, want 403", recDisabled.Code)
	}

	// Enabled FM-only config (0 static collections allowed when FM is enabled).
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	gw, err := New(upstream, testGWToken, "", Config{
		PublicBase:     "https://music.example.com",
		Origins:        []string{"https://blog.example.com"},
		DefaultQuality: "standard",
		FM: &FMConfig{
			Enabled:        true,
			Servers:        []string{"netease"},
			RefreshMinutes: 15,
			Quality:        "exhigh",
		},
	})
	if err != nil {
		t.Fatalf("New FM gateway: %v", err)
	}
	gw.now = func() time.Time { return now }

	// Repeated FM requests hit shared cache (only 1 upstream fetch).
	for i := range 5 {
		req := httptest.NewRequest(http.MethodGet, "/api?server=netease&type=fm", nil)
		req.Header.Set("Origin", "https://blog.example.com")
		rec := httptest.NewRecorder()
		gw.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("FM request %d status = %d: %s", i, rec.Code, rec.Body.String())
		}
	}
	if got := fmFetches.Load(); got != 1 {
		t.Fatalf("expected 1 upstream FM fetch for 5 calls, got %d", got)
	}

	// Disallowed platform returns 403.
	reqQQ := httptest.NewRequest(http.MethodGet, "/api?server=tencent&type=fm", nil)
	reqQQ.Header.Set("Origin", "https://blog.example.com")
	recQQ := httptest.NewRecorder()
	gw.ServeHTTP(recQQ, reqQQ)
	if recQQ.Code != http.StatusForbidden {
		t.Fatalf("unconfigured FM server status = %d, want 403", recQQ.Code)
	}

	// Track 501 from FM pool is permitted, passes fm=1 and FM quality override.
	reqPlay := httptest.NewRequest(http.MethodGet, "/api?server=netease&type=url&id=501", nil)
	reqPlay.Header.Set("Origin", "https://blog.example.com")
	recPlay := httptest.NewRecorder()
	gw.ServeHTTP(recPlay, reqPlay)
	if recPlay.Code != http.StatusFound || recPlay.Header().Get("Location") != "https://cdn.example.com/fm-501.mp3" {
		t.Fatalf("FM track playback = %d %q", recPlay.Code, recPlay.Header().Get("Location"))
	}
	if !sawFMPlayFlag.Load() {
		t.Fatal("expected fm=1 forwarded to upstream /api for FM track playback")
	}
	if got, _ := sawQuality.Load().(string); got != "exhigh" {
		t.Fatalf("expected FM quality override exhigh, got %q", got)
	}

	// Track NOT in FM pool is still rejected with 403!
	reqOther := httptest.NewRequest(http.MethodGet, "/api?server=netease&type=url&id=999", nil)
	reqOther.Header.Set("Origin", "https://blog.example.com")
	recOther := httptest.NewRecorder()
	gw.ServeHTTP(recOther, reqOther)
	if recOther.Code != http.StatusForbidden {
		t.Fatalf("unlisted track status = %d, want 403", recOther.Code)
	}
}

func TestAllPlatformsSingleSongAndQishuiAudioProxy(t *testing.T) {
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/audio/qishui" {
			if r.Header.Get("X-OpenMusic-Signature") == "" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Content-Type", "audio/mp4")
			w.Header().Set("Accept-Ranges", "bytes")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("decrypted-audio-bytes"))
			return
		}
		q := r.URL.Query()
		switch q.Get("server") + ":" + q.Get("type") {
		case "netease:song":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"title":"Solo","author":"A","url":"https://music.example.com/api?server=netease&type=url&id=452804393&redirect=1","pic":"https://p1.music.126.net/a.jpg","lrc":"https://music.example.com/api?server=netease&type=lrc&id=452804393"}]`))
		case "netease:lrc":
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = w.Write([]byte("[00:01.000]Solo"))
		case "kugou:playlist":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"title":"KG","author":"B","url":"https://music.example.com/api?server=kugou&type=url&id=0123456789abcdef0123456789abcdef%2C123&redirect=1","pic":"https://img.kugou.com/a.jpg","lrc":"https://music.example.com/api?server=kugou&type=lrc&id=0123456789abcdef0123456789abcdef"}]`))
		case "kugou:url":
			http.Redirect(w, r, "https://fs.ios.kugou.com/track.mp3", http.StatusFound)
		case "qishui:song":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"title":"QS","author":"C","url":"https://music.example.com/api?server=qishui&type=url&id=7001&redirect=1","pic":"https://img.douyin.com/a.jpg","lrc":"https://music.example.com/api?server=qishui&type=lrc&id=7001"}]`))
		case "qishui:url":
			http.Redirect(w, r, "https://music.example.com/audio/qishui?t=0123456789abcdef0123456789abcdef&k=deadbeef", http.StatusFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	gw, err := New(upstream, testGWToken, "", Config{
		PublicBase: "https://music.example.com",
		Origins:    []string{"https://blog.example.com"},
		Collections: []Collection{
			{Server: "netease", Type: "song", ID: "452804393"},
			{Server: "kugou", Type: "playlist", ID: "collection_1_2"},
			{Server: "qishui", Type: "song", ID: "7001"},
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// 1. NetEase single-song allowlist works and permits its lrc.
	reqSong := httptest.NewRequest(http.MethodGet, "/api?server=netease&type=song&id=452804393", nil)
	reqSong.Header.Set("Origin", "https://blog.example.com")
	recSong := httptest.NewRecorder()
	gw.ServeHTTP(recSong, reqSong)
	if recSong.Code != http.StatusOK {
		t.Fatalf("netease song = %d %s", recSong.Code, recSong.Body.String())
	}
	reqLRC := httptest.NewRequest(http.MethodGet, "/api?server=netease&type=lrc&id=452804393", nil)
	reqLRC.Header.Set("Origin", "https://blog.example.com")
	recLRC := httptest.NewRecorder()
	gw.ServeHTTP(recLRC, reqLRC)
	if recLRC.Code != http.StatusOK || recLRC.Body.String() != "[00:01.000]Solo" {
		t.Fatalf("netease song lrc = %d %q", recLRC.Code, recLRC.Body.String())
	}

	// 2. Kugou playlist + comma-delimited hash,albumAudioID playback works.
	reqKG := httptest.NewRequest(http.MethodGet, "/api?server=kugou&type=url&id=0123456789abcdef0123456789abcdef%2C123", nil)
	reqKG.Header.Set("Origin", "https://blog.example.com")
	recKG := httptest.NewRecorder()
	gw.ServeHTTP(recKG, reqKG)
	if recKG.Code != http.StatusFound || recKG.Header().Get("Location") != "https://fs.ios.kugou.com/track.mp3" {
		t.Fatalf("kugou playback = %d %q", recKG.Code, recKG.Header().Get("Location"))
	}

	// 3. Qishui decrypted audio proxy streams with strict Origin CORS and blocks mode=source.
	reqAudio := httptest.NewRequest(http.MethodGet, "/audio/qishui?t=0123456789abcdef0123456789abcdef&k=deadbeef", nil)
	reqAudio.Header.Set("Origin", "https://blog.example.com")
	recAudio := httptest.NewRecorder()
	gw.ServeHTTP(recAudio, reqAudio)
	if recAudio.Code != http.StatusOK || recAudio.Body.String() != "decrypted-audio-bytes" ||
		recAudio.Header().Get("Access-Control-Allow-Origin") != "https://blog.example.com" {
		t.Fatalf("qishui audio proxy = %d cors=%q body=%q", recAudio.Code, recAudio.Header().Get("Access-Control-Allow-Origin"), recAudio.Body.String())
	}

	reqSource := httptest.NewRequest(http.MethodGet, "/audio/qishui?t=0123456789abcdef0123456789abcdef&mode=source", nil)
	reqSource.Header.Set("Origin", "https://blog.example.com")
	recSource := httptest.NewRecorder()
	gw.ServeHTTP(recSource, reqSource)
	if recSource.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for mode=source on sitegateway, got %d", recSource.Code)
	}
}
