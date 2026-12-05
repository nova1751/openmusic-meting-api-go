package providerhttp

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

var gzipWriterPool = sync.Pool{
	New: func() any {
		return gzip.NewWriter(io.Discard)
	},
}

// AcceptsGzip reports whether r advertises gzip in Accept-Encoding with q > 0.
func AcceptsGzip(r *http.Request) bool {
	if r == nil {
		return false
	}
	for _, header := range r.Header.Values("Accept-Encoding") {
		for part := range strings.SplitSeq(header, ",") {
			coding, params, _ := strings.Cut(part, ";")
			if !strings.EqualFold(strings.TrimSpace(coding), "gzip") {
				continue
			}
			accepted := true
			for param := range strings.SplitSeq(params, ";") {
				key, val, ok := strings.Cut(param, "=")
				if !ok || !strings.EqualFold(strings.TrimSpace(key), "q") {
					continue
				}
				if q, err := strconv.ParseFloat(strings.TrimSpace(val), 64); err == nil && q <= 0 {
					accepted = false
				}
			}
			return accepted
		}
	}
	return false
}

// GzipBytes compresses data with gzip at the requested compression level.
func GzipBytes(data []byte, level int) ([]byte, error) {
	var buf bytes.Buffer
	buf.Grow(len(data) / 2)
	var zw *gzip.Writer
	if level == gzip.DefaultCompression {
		zw = gzipWriterPool.Get().(*gzip.Writer)
		zw.Reset(&buf)
		defer func() {
			zw.Reset(io.Discard)
			gzipWriterPool.Put(zw)
		}()
	} else {
		var err error
		zw, err = gzip.NewWriterLevel(&buf, level)
		if err != nil {
			return nil, err
		}
	}
	if _, err := zw.Write(data); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// WriteJSON writes a JSON response, compressing payloads >= minGzipBytes when
// the client accepts gzip (when minGzipBytes > 0).
func WriteJSON(w http.ResponseWriter, r *http.Request, status int, body any, minGzipBytes int) {
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(body); err != nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	writeCompressed(w, r, status, "application/json; charset=utf-8", buf.Bytes(), minGzipBytes)
}

// WriteText writes a text response, compressing payloads >= minGzipBytes when
// the client accepts gzip (when minGzipBytes > 0).
func WriteText(w http.ResponseWriter, r *http.Request, status int, contentType, text string, minGzipBytes int) {
	writeCompressed(w, r, status, contentType, []byte(text), minGzipBytes)
}

func writeCompressed(w http.ResponseWriter, r *http.Request, status int, contentType string, raw []byte, minGzipBytes int) {
	w.Header().Set("Content-Type", contentType)
	if minGzipBytes > 0 && len(raw) >= minGzipBytes {
		w.Header().Add("Vary", "Accept-Encoding")
		if AcceptsGzip(r) {
			if gz, err := GzipBytes(raw, gzip.DefaultCompression); err == nil && len(gz) < len(raw) {
				w.Header().Set("Content-Encoding", "gzip")
				w.Header().Set("Content-Length", strconv.Itoa(len(gz)))
				w.WriteHeader(status)
				if r == nil || r.Method != http.MethodHead {
					_, _ = w.Write(gz)
				}
				return
			}
		}
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(raw)))
	w.WriteHeader(status)
	if r == nil || r.Method != http.MethodHead {
		_, _ = w.Write(raw)
	}
}
