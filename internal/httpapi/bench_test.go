package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/nova1751/openmusic-meting-api-go/internal/music"
)

func BenchmarkAPICachedPlaylistHit(b *testing.B) {
	items := make([]music.Item, 25)
	for i := range items {
		items[i] = music.Item{
			Title:  "Benchmark Track Title",
			Author: "Benchmark Artist",
			URL:    json.RawMessage(`"1001"`),
			Pic:    json.RawMessage(`"https://p.example/cover.jpg"`),
			Lyric:  json.RawMessage(`"1001"`),
		}
	}
	app := New(options(func(_ context.Context, _ music.Request) (music.Result, error) {
		return music.Result{Items: items}, nil
	}))
	req := httptest.NewRequest(http.MethodGet, "/api?server=netease&type=playlist&id=42", nil)
	req.Header.Set("Authorization", "Bearer "+testToken)
	req.Header.Set("Accept-Encoding", "gzip")
	// Warm the cache.
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		b.Fatalf("warm status=%d", w.Code)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status=%d", rec.Code)
		}
	}
}

func BenchmarkAPIUpstreamSimulated5ms(b *testing.B) {
	makeApp := func() *Server {
		return New(options(func(_ context.Context, _ music.Request) (music.Result, error) {
			time.Sleep(5 * time.Millisecond)
			return music.Result{Lyrics: music.Lyrics{Lyric: "[00:01.00]hello world"}}, nil
		}))
	}

	b.Run("uncached_cookie_bypass", func(b *testing.B) {
		app := makeApp()
		req := httptest.NewRequest(http.MethodGet, "/api?server=netease&type=lrc&id=1", nil)
		req.Header.Set("Authorization", "Bearer "+testToken)
		req.Header.Set("X-OpenMusic-Cookie", "MUSIC_U=bypass")
		b.ResetTimer()
		for b.Loop() {
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				b.Fatalf("status=%d", rec.Code)
			}
		}
	})

	b.Run("cached_public_hit", func(b *testing.B) {
		app := makeApp()
		req := httptest.NewRequest(http.MethodGet, "/api?server=netease&type=lrc&id=1", nil)
		req.Header.Set("Authorization", "Bearer "+testToken)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				b.Fatalf("status=%d", rec.Code)
			}
		}
	})
}
