package auth

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func BenchmarkVerifyBearerOnly(b *testing.B) {
	v := New(key, false)
	req := httptest.NewRequest(http.MethodGet, "/api?server=netease&type=playlist&id=42", nil)
	req.Header.Set("Authorization", "Bearer "+key)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if code := v.Verify(req, nil); code != "" {
			b.Fatalf("code=%q", code)
		}
	}
}

func BenchmarkVerifySignedAssertion(b *testing.B) {
	now := time.Unix(1_890_000_000, 0)
	v := New(key, true)
	v.now = func() time.Time { return now }
	reqs := make([]*http.Request, 1024)
	for i := range reqs {
		claims := fmt.Sprintf(`{"v":1,"sub":"openmusic:system","purpose":"system","ts":%d,"nonce":"%024d"}`, now.Unix(), i)
		reqs[i] = signed(b, http.MethodGet, "/api?server=netease&type=playlist&id=42", claims, nil)
	}
	b.ReportAllocs()
	b.ResetTimer()
	i := 0
	for b.Loop() {
		idx := i % len(reqs)
		if idx == 0 && i > 0 {
			v = New(key, true)
			v.now = func() time.Time { return now }
		}
		if code := v.Verify(reqs[idx], nil); code != "" {
			b.Fatalf("code=%q", code)
		}
		i++
	}
}
