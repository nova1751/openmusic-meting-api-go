package qishui

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

type diskCache struct {
	dir string
	mu  sync.Mutex
}

// EnableDiskCache enables the shared cache layout used by the standalone
// service. The caller supplies an application-owned directory.
func (a *Audio) EnableDiskCache(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	d := &diskCache{dir: dir}
	d.mu.Lock()
	d.prune()
	d.mu.Unlock()
	a.disk = d
	return nil
}

// open returns an open file handle for a valid cached audio track so callers
// can stream directly via http.ServeContent without buffering in Go heap.
func (d *diskCache) open(key [sha1.Size]byte) (*os.File, time.Time, string, bool) {
	if d == nil {
		return nil, time.Time{}, "", false
	}
	filename := filepath.Join(d.dir, hex.EncodeToString(key[:])+".audio")
	info, err := os.Lstat(filename)
	if err != nil || !info.Mode().IsRegular() || info.Size() < 8 || info.Size() > maxAudio || time.Since(info.ModTime()) >= cacheTTL {
		return nil, time.Time{}, "", false
	}
	file, err := os.Open(filename)
	if err != nil {
		return nil, time.Time{}, "", false
	}
	var header [8]byte
	if _, err := io.ReadFull(file, header[:]); err != nil {
		_ = file.Close()
		return nil, time.Time{}, "", false
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		_ = file.Close()
		return nil, time.Time{}, "", false
	}
	switch {
	case bytes.HasPrefix(header[:], []byte("fLaC")):
		return file, info.ModTime(), "audio/flac", true
	case string(header[4:8]) == "ftyp" || string(header[4:8]) == "moov":
		return file, info.ModTime(), "audio/mp4", true
	default:
		_ = file.Close()
		return nil, time.Time{}, "", false
	}
}

func (d *diskCache) write(key [sha1.Size]byte, data []byte) {
	if d == nil || len(data) > maxAudio {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	file, err := os.CreateTemp(d.dir, ".audio-*")
	if err != nil {
		return
	}
	path := file.Name()
	defer os.Remove(path)
	_, err = file.Write(data)
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		return
	}
	if err := os.Rename(path, filepath.Join(d.dir, hex.EncodeToString(key[:])+".audio")); err != nil {
		return
	}
	d.prune()
}

func (d *diskCache) prune() {
	entries, err := os.ReadDir(d.dir)
	if err != nil {
		return
	}
	type entry struct {
		name string
		time time.Time
		size int64
	}
	var files []entry
	var total int64
	for _, r := range entries {
		name := r.Name()
		// Clean up orphaned temp files left behind by interrupted writes.
		if strings.HasPrefix(name, ".audio-") {
			if info, err := r.Info(); err == nil && info.Mode().IsRegular() && time.Since(info.ModTime()) >= 5*time.Minute {
				_ = os.Remove(filepath.Join(d.dir, name))
			}
			continue
		}
		key, ok := strings.CutSuffix(name, ".audio")
		if !ok || len(key) != 2*sha1.Size {
			continue
		}
		if _, err := hex.DecodeString(key); err != nil {
			continue
		}
		info, err := r.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if time.Since(info.ModTime()) >= cacheTTL {
			_ = os.Remove(filepath.Join(d.dir, name))
			continue
		}
		total += info.Size()
		files = append(files, entry{name: name, time: info.ModTime(), size: info.Size()})
	}
	slices.SortFunc(files, func(a, b entry) int { return a.time.Compare(b.time) })
	for _, file := range files {
		if total <= maxDiskCache {
			break
		}
		if os.Remove(filepath.Join(d.dir, file.name)) == nil {
			total -= file.size
		}
	}
}
