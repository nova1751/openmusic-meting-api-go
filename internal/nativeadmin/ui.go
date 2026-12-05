package nativeadmin

import (
	"bytes"
	"compress/gzip"
	"embed"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"

	"github.com/nova1751/openmusic-meting-api-go/internal/providerhttp"
)

// The admin UI is built from web/admin with Vite into ui/dist, which is not
// committed: CI, the Dockerfile and the release scripts build it before
// compiling. The committed ui/.gitignore keeps the embed pattern valid when
// the UI has not been built; the server then answers the admin page with 503
// and local development uses the Vite dev server instead (see README).
//
//go:embed all:ui
var embeddedUI embed.FS

// uiFiles is the Vite output directory. Tests replace it with a fixture.
var (
	defaultUIFiles     = mustSub(embeddedUI, "ui/dist")
	uiFiles            = defaultUIFiles
	embeddedGzipAssets sync.Map
	embeddedPageOnce   sync.Once
	embeddedPageParts  [][]byte
	embeddedPageStatic int
	embeddedPageErr    error
)

func mustSub(fsys fs.FS, dir string) fs.FS {
	sub, err := fs.Sub(fsys, dir)
	if err != nil {
		panic(err)
	}
	return sub
}

const (
	assetsRoot = "/admin/assets/"
	// Vite writes this placeholder wherever a CSP nonce is required.
	noncePlaceholder = "__CSP_NONCE__"
)

const pagePolicy = "default-src 'self'; script-src 'self' 'nonce-%[1]s'; style-src 'self' 'nonce-%[1]s'; " +
	"img-src 'self'; object-src 'none'; frame-src 'none'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'"

// servePage writes the single-page app shell with a fresh nonce. Radix UI
// injects <style> elements at runtime, which a plain 'self' policy rejects.
// Note: HTML with a per-request CSP nonce is never gzip-compressed (BREACH).
func servePage(w http.ResponseWriter) {
	servePageRequest(w, nil)
}

func loadPageTemplate() ([][]byte, int, error) {
	if uiFiles == defaultUIFiles {
		embeddedPageOnce.Do(func() {
			raw, err := fs.ReadFile(defaultUIFiles, "index.html")
			if err != nil {
				embeddedPageErr = err
				return
			}
			embeddedPageParts = bytes.Split(raw, []byte(noncePlaceholder))
			for _, part := range embeddedPageParts {
				embeddedPageStatic += len(part)
			}
		})
		return embeddedPageParts, embeddedPageStatic, embeddedPageErr
	}
	raw, err := fs.ReadFile(uiFiles, "index.html")
	if err != nil {
		return nil, 0, err
	}
	parts := bytes.Split(raw, []byte(noncePlaceholder))
	staticLen := 0
	for _, part := range parts {
		staticLen += len(part)
	}
	return parts, staticLen, nil
}

func servePageRequest(w http.ResponseWriter, r *http.Request) {
	parts, staticLen, err := loadPageTemplate()
	if err != nil {
		http.Error(w, "admin UI is not built: run `pnpm run build` in web/admin, or use `pnpm dev` there during development",
			http.StatusServiceUnavailable)
		return
	}
	nonce, err := randomToken(18)
	if err != nil {
		http.Error(w, "nonce unavailable", http.StatusServiceUnavailable)
		return
	}
	nonceBytes := []byte(nonce)
	totalLen := staticLen + max(len(parts)-1, 0)*len(nonceBytes)
	w.Header().Set("Content-Security-Policy", strings.ReplaceAll(pagePolicy, "%[1]s", nonce))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(totalLen))
	w.WriteHeader(http.StatusOK)
	if r == nil || r.Method != http.MethodHead {
		for i, part := range parts {
			if i > 0 {
				_, _ = w.Write(nonceBytes)
			}
			_, _ = w.Write(part)
		}
	}
}

func isCompressibleAsset(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".js", ".css", ".svg", ".json", ".txt", ".wasm", ".map":
		return true
	default:
		return false
	}
}

func compressedAsset(name string, raw []byte) ([]byte, bool) {
	if len(raw) < 256 || !isCompressibleAsset(name) {
		return nil, false
	}
	if uiFiles == defaultUIFiles {
		if cached, ok := embeddedGzipAssets.Load(name); ok {
			gz := cached.([]byte)
			return gz, len(gz) > 0 && len(gz) < len(raw)
		}
		gz, err := providerhttp.GzipBytes(raw, gzip.BestCompression)
		if err != nil || len(gz) >= len(raw) {
			embeddedGzipAssets.Store(name, []byte(nil))
			return nil, false
		}
		actual, _ := embeddedGzipAssets.LoadOrStore(name, gz)
		gz = actual.([]byte)
		return gz, len(gz) > 0 && len(gz) < len(raw)
	}
	gz, err := providerhttp.GzipBytes(raw, gzip.DefaultCompression)
	if err != nil || len(gz) >= len(raw) {
		return nil, false
	}
	return gz, true
}

// serveAsset serves the content-hashed files Vite places in ui/dist/assets.
func serveAsset(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, assetsRoot)
	if name == "" || strings.Contains(name, "/") || !fs.ValidPath(name) {
		http.NotFound(w, r)
		return
	}
	data, err := fs.ReadFile(uiFiles, "assets/"+name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	contentType := mime.TypeByExtension(path.Ext(name))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	// File names change whenever content does.
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	if isCompressibleAsset(name) {
		w.Header().Add("Vary", "Accept-Encoding")
		if providerhttp.AcceptsGzip(r) {
			if gz, ok := compressedAsset(name, data); ok {
				w.Header().Set("Content-Encoding", "gzip")
				w.Header().Set("Content-Length", strconv.Itoa(len(gz)))
				w.WriteHeader(http.StatusOK)
				if r.Method != http.MethodHead {
					_, _ = w.Write(gz)
				}
				return
			}
		}
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}
