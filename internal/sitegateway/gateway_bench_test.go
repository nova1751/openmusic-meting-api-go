package sitegateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func newBenchGateway(b *testing.B) *Gateway {
	b.Helper()
	longLyrics := strings.Repeat("[00:10.00]Lyrics line repeated so gzip shrinks it cleanly\n", 25)
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch q.Get("type") {
		case "playlist":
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
		case "lrc":
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = io.WriteString(w, longLyrics)
		case "url":
			http.Redirect(w, r, "https://cdn.example/audio/"+q.Get("id")+".mp3", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	})
	gw, err := New(upstream, testGWToken, testGWSecret, Config{
		PublicBase:  "https://music.example",
		Origins:     []string{"https://blog.example"},
		RateLimit:   &RateLimitConfig{Disabled: true},
		Collections: []Collection{{Server: "netease", Type: "playlist", ID: "42"}},
	})
	if err != nil {
		b.Fatal(err)
	}
	// Warm collection, lyric, and url caches before timing.
	for _, target := range []string{
		"/api?server=netease&type=playlist&id=42",
		"/api?server=netease&type=lrc&id=1000",
		"/api?server=netease&type=url&id=1000",
	} {
		w := httptest.NewRecorder()
		gw.ServeHTTP(w, newTestRequest(http.MethodGet, target, true, ""))
		if w.Code != http.StatusOK && w.Code != http.StatusFound {
			b.Fatalf("warm %s: %d", target, w.Code)
		}
	}
	return gw
}

func BenchmarkSiteGatewayCollectionHitGzip(b *testing.B) {
	gw := newBenchGateway(b)
	req := newTestRequest(http.MethodGet, "/api?server=netease&type=playlist&id=42", true, "")
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		w := httptest.NewRecorder()
		gw.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			b.Fatalf("status=%d", w.Code)
		}
	}
}

func BenchmarkSiteGatewayCollectionHit304(b *testing.B) {
	gw := newBenchGateway(b)
	warm := httptest.NewRecorder()
	gw.ServeHTTP(warm, newTestRequest(http.MethodGet, "/api?server=netease&type=playlist&id=42", true, ""))
	req := newTestRequest(http.MethodGet, "/api?server=netease&type=playlist&id=42", true, warm.Header().Get("ETag"))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		w := httptest.NewRecorder()
		gw.ServeHTTP(w, req)
		if w.Code != http.StatusNotModified {
			b.Fatalf("status=%d", w.Code)
		}
	}
}

func BenchmarkSiteGatewayLRCHitGzip(b *testing.B) {
	gw := newBenchGateway(b)
	req := newTestRequest(http.MethodGet, "/api?server=netease&type=lrc&id=1000", true, "")
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		w := httptest.NewRecorder()
		gw.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			b.Fatalf("status=%d", w.Code)
		}
	}
}

func BenchmarkSiteGatewayURLHit(b *testing.B) {
	gw := newBenchGateway(b)
	req := newTestRequest(http.MethodGet, "/api?server=netease&type=url&id=1000", false, "")
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		w := httptest.NewRecorder()
		gw.ServeHTTP(w, req)
		if w.Code != http.StatusFound {
			b.Fatalf("status=%d", w.Code)
		}
	}
}
