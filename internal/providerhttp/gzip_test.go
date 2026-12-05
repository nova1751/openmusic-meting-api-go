package providerhttp

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWriteTextGzipAndHEAD(t *testing.T) {
	longText := strings.Repeat("[00:10.00]Lyrics line repeated for compression test\n", 20)

	// Gzipped GET response.
	req := httptest.NewRequest(http.MethodGet, "/lrc", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	WriteText(rec, req, http.StatusOK, "text/plain; charset=utf-8", longText, 512)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Encoding") != "gzip" ||
		rec.Header().Get("Vary") != "Accept-Encoding" || rec.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatalf("unexpected headers/status: %d %v", rec.Code, rec.Header())
	}
	zr, err := gzip.NewReader(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := io.ReadAll(zr)
	_ = zr.Close()
	if err != nil || string(decoded) != longText {
		t.Fatalf("decoded mismatch: err=%v len=%d", err, len(decoded))
	}

	// Plain GET fallback without Accept-Encoding.
	plainReq := httptest.NewRequest(http.MethodGet, "/lrc", nil)
	plainRec := httptest.NewRecorder()
	WriteText(plainRec, plainReq, http.StatusOK, "text/plain; charset=utf-8", longText, 512)
	if plainRec.Header().Get("Content-Encoding") != "" || plainRec.Header().Get("Vary") != "Accept-Encoding" ||
		plainRec.Body.String() != longText {
		t.Fatalf("plain fallback mismatch: headers=%v", plainRec.Header())
	}

	// HEAD writes headers without a body.
	headReq := httptest.NewRequest(http.MethodHead, "/lrc", nil)
	headReq.Header.Set("Accept-Encoding", "gzip")
	headRec := httptest.NewRecorder()
	WriteText(headRec, headReq, http.StatusOK, "text/plain; charset=utf-8", longText, 512)
	if headRec.Code != http.StatusOK || headRec.Body.Len() != 0 || headRec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("HEAD mismatch: code=%d body=%d headers=%v", headRec.Code, headRec.Body.Len(), headRec.Header())
	}
}

func TestClientAddress(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "127.0.0.1:4321"
	req.Header.Set("X-Forwarded-For", "198.51.100.1, 203.0.113.9")
	if got := ClientAddress(req, "X-Forwarded-For"); got != "203.0.113.9" {
		t.Fatalf("got %q, want 203.0.113.9", got)
	}
	req.Header.Set("X-Real-IP", "2001:db8:1:2:3:4:5:6")
	if got := ClientAddress(req, "X-Real-Ip"); got != "2001:db8:1:2::/64" {
		t.Fatalf("got %q, want 2001:db8:1:2::/64", got)
	}
	if got := ClientAddress(req, ""); got != "127.0.0.1" {
		t.Fatalf("got %q, want 127.0.0.1", got)
	}
}
