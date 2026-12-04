package nativeadmin

import (
	"bytes"
	"embed"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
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
var uiFiles = mustSub(embeddedUI, "ui/dist")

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
	"img-src 'self'; frame-src 'self'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'"

// servePage writes the single-page app shell with a fresh nonce. Radix UI
// injects <style> elements at runtime, which a plain 'self' policy rejects.
func servePage(w http.ResponseWriter) {
	page, err := fs.ReadFile(uiFiles, "index.html")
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
	page = bytes.ReplaceAll(page, []byte(noncePlaceholder), []byte(nonce))
	w.Header().Set("Content-Security-Policy", strings.ReplaceAll(pagePolicy, "%[1]s", nonce))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(page)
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
	_, _ = w.Write(data)
}
