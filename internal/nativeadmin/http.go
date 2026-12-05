package nativeadmin

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/nova1751/openmusic-meting-api-go/internal/adminapi"
)

// maxBody bounds every admin request body; the largest is a cookie of a few KiB.
const maxBody = 8 << 10

const defaultPolicy = "default-src 'none'; frame-ancestors 'none'"

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, adminapi.ErrorResponse{Error: message})
}

func writePNG(w http.ResponseWriter, image []byte) {
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(image)
}

// decodeJSON reads exactly one non-null JSON object with no unknown fields.
func decodeJSON(r *http.Request, value any) error {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return errors.New("JSON required")
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return errors.New("JSON object required")
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return err
	}
	if decoder.Decode(new(any)) != io.EOF {
		return errors.New("trailing data after JSON")
	}
	return nil
}

// canonicalOrigin reduces an origin to scheme://host[:port] with a lowercase
// host and without the scheme's default port, so equivalent spellings of the
// configured origin compare equal.
func canonicalOrigin(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Opaque != "" ||
		u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
		(u.Scheme != "https" && u.Scheme != "http") {
		return "", false
	}
	host, port := strings.ToLower(u.Hostname()), u.Port()
	if u.Scheme == "https" && port == "443" || u.Scheme == "http" && port == "80" {
		port = ""
	}
	if port != "" || strings.Contains(host, ":") {
		host = net.JoinHostPort(host, port)
		host = strings.TrimSuffix(host, ":")
	}
	return u.Scheme + "://" + host, true
}

type access int

const (
	public access = iota
	signedIn
	adminOnly
)

type handler func(w http.ResponseWriter, r *http.Request, s *session)

// handle registers an API route behind the checks its access level needs.
// State-changing requests must come from the configured origin and carry the
// session's CSRF token.
func (a *Admin) handle(pattern string, level access, h handler) {
	a.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		unsafe := r.Method != http.MethodGet && r.Method != http.MethodHead
		if unsafe {
			r.Body = http.MaxBytesReader(w, r.Body, maxBody)
			if origin, ok := canonicalOrigin(r.Header.Get("Origin")); !ok || origin != a.origin {
				writeError(w, http.StatusForbidden, "请求来源不允许")
				return
			}
		}
		if level == public {
			h(w, r, nil)
			return
		}
		s := a.sessions.fromRequest(r)
		if s == nil {
			writeError(w, http.StatusUnauthorized, "请先登录")
			return
		}
		if unsafe && !equal(r.Header.Get("X-CSRF-Token"), s.csrf) {
			writeError(w, http.StatusForbidden, "请求校验失败，请刷新页面")
			return
		}
		if level == adminOnly && s.role != string(adminapi.RoleAdmin) {
			writeError(w, http.StatusForbidden, "权限不足")
			return
		}
		h(w, r, s)
	})
}

// ServeHTTP applies the admin security headers and dispatches to the page,
// the static assets or the API.
func (a *Admin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	header := w.Header()
	header.Del("Access-Control-Allow-Origin")
	header.Set("Cache-Control", "no-store, private")
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("X-Frame-Options", "DENY")
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("Cross-Origin-Opener-Policy", "same-origin")
	header.Set("Cross-Origin-Resource-Policy", "same-origin")
	header.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=()")
	header.Set("Content-Security-Policy", defaultPolicy)
	if (r.Method == http.MethodGet || r.Method == http.MethodHead) && a.PagePath(r.URL.Path) {
		servePageRequest(w, r)
		return
	}
	a.mux.ServeHTTP(w, r)
}
