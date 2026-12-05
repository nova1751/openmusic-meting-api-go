package sitegateway

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
)

func TestCollectionPreGzipAndETagNotModified(t *testing.T) {
	const (
		token  = "site-gateway-upstream-token-32-chars!"
		secret = "site-gateway-origin-secret-32-chars!!"
	)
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
				"pic":    "https://p.example/cover/" + id + ".jpg",
				"lrc":    "https://music.example/api?server=netease&type=lrc&id=" + id,
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(tracks)
	})
	gw, err := New(upstream, token, secret, Config{
		PublicBase:  "https://music.example",
		Origins:     []string{"https://blog.example"},
		Collections: []Collection{{Server: "netease", Type: "playlist", ID: "42"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	doReq := func(acceptGzip bool, ifNoneMatch string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api?server=netease&type=playlist&id=42", nil)
		req.Header.Set("X-Music-Origin-Key", secret)
		req.Header.Set("Origin", "https://blog.example")
		if acceptGzip {
			req.Header.Set("Accept-Encoding", "gzip")
		}
		if ifNoneMatch != "" {
			req.Header.Set("If-None-Match", ifNoneMatch)
		}
		w := httptest.NewRecorder()
		gw.ServeHTTP(w, req)
		return w
	}

	// First request builds cache and returns pre-compressed gzip + ETag.
	first := doReq(true, "")
	if first.Code != http.StatusOK || first.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("first: code=%d headers=%v", first.Code, first.Header())
	}
	etag := first.Header().Get("ETag")
	if etag == "" || first.Header().Get("Cache-Control") != "private, no-cache" {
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

	// Conditional request with matching ETag returns 304 without body.
	notMod := doReq(true, etag)
	if notMod.Code != http.StatusNotModified || notMod.Body.Len() != 0 || notMod.Header().Get("ETag") != etag {
		t.Fatalf("304 check: code=%d len=%d headers=%v", notMod.Code, notMod.Body.Len(), notMod.Header())
	}

	// Weak ETag also matches.
	weakNotMod := doReq(false, "W/"+etag)
	if weakNotMod.Code != http.StatusNotModified {
		t.Fatalf("weak ETag check: code=%d", weakNotMod.Code)
	}

	// Plain (non-gzip) clients receive raw JSON without Content-Encoding.
	plain := doReq(false, "")
	if plain.Code != http.StatusOK || plain.Header().Get("Content-Encoding") != "" || !bytes.Equal(plain.Body.Bytes(), raw) {
		t.Fatalf("plain check: code=%d headers=%v", plain.Code, plain.Header())
	}

	// Concurrent cache reads are race-free and reuse the single upstream load.
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			res := doReq(true, "")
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
