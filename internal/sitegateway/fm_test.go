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
