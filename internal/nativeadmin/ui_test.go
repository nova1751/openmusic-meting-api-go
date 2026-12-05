package nativeadmin

import (
	"bytes"
	"compress/gzip"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

// useUIFixture stands in for the Vite build so these tests do not depend on
// web/admin having been built.
func useUIFixture(t *testing.T) {
	t.Helper()
	previous := uiFiles
	uiFiles = fstest.MapFS{
		"index.html": {Data: []byte(`<!doctype html><script type="module" nonce="` + noncePlaceholder +
			`" src="/admin/assets/index-abc.js"></script>`)},
		"assets/index-abc.js": {Data: []byte("export {}")},
	}
	t.Cleanup(func() { uiFiles = previous })
}

// TestBuiltUIUsesNoncePlaceholder checks the real Vite output when present
// (CI builds web/admin before running Go tests).
func TestBuiltUIUsesNoncePlaceholder(t *testing.T) {
	page, err := fs.ReadFile(uiFiles, "index.html")
	if err != nil {
		t.Skip("admin UI not built; run `pnpm run build` in web/admin")
	}
	if !bytes.Contains(page, []byte(`nonce="`+noncePlaceholder+`"`)) {
		t.Fatalf("built index.html lacks the %s nonce placeholder", noncePlaceholder)
	}
	if names, _ := fs.Glob(uiFiles, "assets/*.js"); len(names) == 0 {
		t.Fatal("built UI has no scripts in assets/")
	}
}

func TestServePageWithoutBuild(t *testing.T) {
	previous := uiFiles
	uiFiles = fstest.MapFS{}
	t.Cleanup(func() { uiFiles = previous })
	w := httptest.NewRecorder()
	servePage(w)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status %d, want 503", w.Code)
	}
}

func TestServePageInjectsNonce(t *testing.T) {
	useUIFixture(t)
	first, second := httptest.NewRecorder(), httptest.NewRecorder()
	servePage(first)
	servePage(second)
	body := first.Body.String()
	if first.Code != http.StatusOK || strings.Contains(body, noncePlaceholder) {
		t.Fatalf("status %d, placeholder left in page", first.Code)
	}
	policy := first.Header().Get("Content-Security-Policy")
	match := regexp.MustCompile(`script-src 'self' 'nonce-([A-Za-z0-9_-]+)'`).FindStringSubmatch(policy)
	if match == nil || !strings.Contains(policy, "style-src 'self' 'nonce-"+match[1]+"'") {
		t.Fatalf("policy lacks nonce: %q", policy)
	}
	if !strings.Contains(policy, "frame-src 'none'") {
		t.Fatalf("policy should forbid frames: %q", policy)
	}
	if !strings.Contains(body, `nonce="`+match[1]+`"`) {
		t.Fatal("page nonce does not match policy")
	}
	if second.Header().Get("Content-Security-Policy") == policy {
		t.Fatal("nonce reused across responses")
	}
}

func TestServeAsset(t *testing.T) {
	useUIFixture(t)
	name := "index-abc.js"
	w := httptest.NewRecorder()
	serveAsset(w, httptest.NewRequest(http.MethodGet, assetsRoot+name, nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Type"), "javascript") {
		t.Fatalf("status %d, type %q", w.Code, w.Header().Get("Content-Type"))
	}
	if !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("cache header %q", w.Header().Get("Cache-Control"))
	}
	for _, path := range []string{assetsRoot, assetsRoot + "missing.js", assetsRoot + "../index.html", assetsRoot + "a/b.js"} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.URL.Path = path
		w := httptest.NewRecorder()
		serveAsset(w, r)
		if w.Code != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", path, w.Code)
		}
	}
}

func TestServeAssetGzipAndHeadSupport(t *testing.T) {
	largeJS := strings.Repeat("console.log('openmusic-meting');", 40)
	previous := uiFiles
	uiFiles = fstest.MapFS{
		"index.html":          {Data: []byte(`<!doctype html><script nonce="` + noncePlaceholder + `"></script>`)},
		"assets/app-123.js":   {Data: []byte(largeJS)},
		"assets/logo-123.png": {Data: bytes.Repeat([]byte{0x89, 'P', 'N', 'G'}, 128)},
	}
	t.Cleanup(func() { uiFiles = previous })

	// Gzip requested -> compressed JS with Vary: Accept-Encoding.
	req := httptest.NewRequest(http.MethodGet, assetsRoot+"app-123.js", nil)
	req.Header.Set("Accept-Encoding", "deflate, gzip;q=0.8")
	w := httptest.NewRecorder()
	serveAsset(w, req)
	if w.Code != http.StatusOK || w.Header().Get("Content-Encoding") != "gzip" || w.Header().Get("Vary") != "Accept-Encoding" {
		t.Fatalf("gzip headers: %d %v", w.Code, w.Header())
	}
	zr, err := gzip.NewReader(bytes.NewReader(w.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := io.ReadAll(zr)
	_ = zr.Close()
	if err != nil || string(decoded) != largeJS {
		t.Fatalf("gunzipped mismatch: %v", err)
	}

	// gzip;q=0 -> uncompressed JS, still advertises Vary.
	rejected := httptest.NewRequest(http.MethodGet, assetsRoot+"app-123.js", nil)
	rejected.Header.Set("Accept-Encoding", "gzip;q=0")
	wNoGz := httptest.NewRecorder()
	serveAsset(wNoGz, rejected)
	if wNoGz.Header().Get("Content-Encoding") != "" || wNoGz.Body.String() != largeJS {
		t.Fatalf("q=0 response unexpected: enc=%q len=%d", wNoGz.Header().Get("Content-Encoding"), wNoGz.Body.Len())
	}

	// Binary PNG is not compressed even when gzip is accepted.
	pngReq := httptest.NewRequest(http.MethodGet, assetsRoot+"logo-123.png", nil)
	pngReq.Header.Set("Accept-Encoding", "gzip")
	wPng := httptest.NewRecorder()
	serveAsset(wPng, pngReq)
	if wPng.Header().Get("Content-Encoding") != "" || wPng.Header().Get("Vary") != "" {
		t.Fatalf("png should not be compressed: %v", wPng.Header())
	}

	// HEAD /admin returns CSP headers + empty body.
	headReq := httptest.NewRequest(http.MethodHead, "/", nil)
	wHead := httptest.NewRecorder()
	servePageRequest(wHead, headReq)
	if wHead.Code != http.StatusOK || wHead.Body.Len() != 0 || wHead.Header().Get("Content-Security-Policy") == "" ||
		wHead.Header().Get("Content-Length") == "0" || wHead.Header().Get("Content-Encoding") != "" {
		t.Fatalf("HEAD page: %d body=%d headers=%v", wHead.Code, wHead.Body.Len(), wHead.Header())
	}
}
