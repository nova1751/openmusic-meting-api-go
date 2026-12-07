package sitegateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestReloaderHotSwapAndLifecycle(t *testing.T) {
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		switch r.URL.Query().Get("id") {
		case "101":
			_, _ = w.Write([]byte(`[{"name":"First","url":"https://music.example.com/api?server=netease&type=url&id=1"}]`))
		case "202":
			_, _ = w.Write([]byte(`[{"name":"Second","url":"https://music.example.com/api?server=netease&type=url&id=2"}]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	reloader, err := NewReloader(upstream, testGWToken, "")
	if err != nil {
		t.Fatal(err)
	}

	// Unconfigured reloader still passes /health and answers 503 for /api.
	healthRec := httptest.NewRecorder()
	reloader.ServeHTTP(healthRec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if healthRec.Code != http.StatusOK || healthRec.Body.String() != "ok" {
		t.Fatalf("unconfigured /health = %d %q", healthRec.Code, healthRec.Body.String())
	}
	unconfRec := httptest.NewRecorder()
	reloader.ServeHTTP(unconfRec, httptest.NewRequest(http.MethodGet, "/api?server=netease&type=playlist&id=101", nil))
	if unconfRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured /api = %d, want 503", unconfRec.Code)
	}

	// Apply initial config before Start.
	cfg1 := Config{
		PublicBase:     "https://music.example.com/",
		Origins:        []string{"https://BLOG.Example.com", "https://blog.example.com"},
		DefaultQuality: "EXHIGH",
		Collections:    []Collection{{Server: "netease", Type: "playlist", ID: "101"}},
	}
	norm, err := reloader.Apply(cfg1)
	if err != nil {
		t.Fatalf("Apply cfg1: %v", err)
	}
	if norm.PublicBase != "https://music.example.com" || len(norm.Origins) != 1 || norm.Origins[0] != "https://blog.example.com" || norm.DefaultQuality != "exhigh" {
		t.Fatalf("unexpected normalized config: %+v", norm)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		reloader.Start(ctx)
		close(done)
	}()

	req1 := httptest.NewRequest(http.MethodGet, "/api?server=netease&type=playlist&id=101", nil)
	req1.Header.Set("Origin", "https://blog.example.com")
	rec1 := httptest.NewRecorder()
	reloader.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("playlist 101 status = %d", rec1.Code)
	}

	// Invalid update must not disturb the live gateway.
	if _, err := reloader.Apply(Config{PublicBase: "http://insecure.example"}); err == nil {
		t.Fatal("expected invalid config error")
	}
	rec1Again := httptest.NewRecorder()
	reloader.ServeHTTP(rec1Again, req1)
	if rec1Again.Code != http.StatusOK {
		t.Fatalf("playlist 101 after rejected update = %d", rec1Again.Code)
	}

	// Hot swap to playlist 202 under concurrent reads.
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 20 {
				r := httptest.NewRequest(http.MethodGet, "/api?server=netease&type=playlist&id=101", nil)
				r.Header.Set("Origin", "https://blog.example.com")
				reloader.ServeHTTP(httptest.NewRecorder(), r)
			}
		})
	}
	cfg2 := Config{
		PublicBase:  "https://music.example.com",
		Origins:     []string{"https://blog.example.com"},
		Collections: []Collection{{Server: "netease", Type: "playlist", ID: "202", Quality: "standard"}},
		RateLimit:   &RateLimitConfig{RequestsPerMinute: 1000, Burst: 200},
	}
	if _, err := reloader.Apply(cfg2); err != nil {
		t.Fatalf("Apply cfg2: %v", err)
	}
	wg.Wait()

	recOld := httptest.NewRecorder()
	reloader.ServeHTTP(recOld, req1)
	if recOld.Code != http.StatusForbidden {
		t.Fatalf("removed playlist 101 = %d, want 403", recOld.Code)
	}
	req2 := httptest.NewRequest(http.MethodGet, "/api?server=netease&type=playlist&id=202", nil)
	req2.Header.Set("Origin", "https://blog.example.com")
	rec2 := httptest.NewRecorder()
	reloader.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("new playlist 202 = %d, want 200", rec2.Code)
	}

	reloader.Clear()
	if _, ok := reloader.Config(); ok {
		t.Fatal("expected Config() false after Clear()")
	}

	cancel()
	<-done
}
