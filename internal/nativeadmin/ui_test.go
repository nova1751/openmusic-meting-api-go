package nativeadmin

import (
	"bytes"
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
