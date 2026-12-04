package nativeadmin

import (
	"crypto/sha256"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

const (
	// maxLoginFails wrong passwords for one username from one client lock that pair.
	maxLoginFails = 5
	// maxClientFails wrong passwords from one client, for any usernames, lock the client.
	maxClientFails = 20
	loginWindow    = 15 * time.Minute
	lockout        = 15 * time.Minute
	// passwordChecks bounds concurrent password hashing (about 19 MiB each).
	passwordChecks = 4
)

// clientAddress identifies the browser behind the reverse proxy. The admin
// only listens on loopback (see cmd/meting), so the peer is always that proxy.
// Only the one header the operator names is trusted, because a proxy passes
// any other client-supplied header through unchanged; for X-Forwarded-For
// that is the rightmost entry, the one the proxy appended. IPv6 clients are
// grouped by /64, the smallest block an attacker usually controls.
func clientAddress(r *http.Request, header string) string {
	candidates := []string{}
	if header != "" {
		if values := r.Header.Values(header); len(values) > 0 {
			parts := strings.Split(values[len(values)-1], ",")
			candidates = append(candidates, parts[len(parts)-1])
		}
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		candidates = append(candidates, host)
	}
	for _, candidate := range candidates {
		addr, err := netip.ParseAddr(strings.TrimSpace(candidate))
		if err != nil {
			continue
		}
		addr = addr.Unmap().WithZone("")
		if addr.Is6() {
			return netip.PrefixFrom(addr, 64).Masked().String()
		}
		return addr.String()
	}
	return "unknown"
}

type failures struct {
	count       int
	since       time.Time
	lockedUntil time.Time
}

// add counts one failure within the window and locks after limit.
func (f failures) add(now time.Time, limit int) failures {
	if now.Sub(f.since) > loginWindow {
		f = failures{since: now}
	}
	f.count++
	if f.count >= limit {
		f = failures{since: now, lockedUntil: now.Add(lockout)}
	}
	return f
}

// loginLimiter slows password guessing without letting one client lock the
// account for everybody else: a username is locked only for the client that
// guessed wrong, and a client that guesses many usernames is locked itself.
type loginLimiter struct {
	mu      sync.Mutex
	pairs   map[[32]byte]failures
	clients map[string]failures
	now     func() time.Time
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{pairs: map[[32]byte]failures{}, clients: map[string]failures{}, now: time.Now}
}

func pairKey(username, client string) [32]byte {
	return sha256.Sum256([]byte("login\x00" + username + "\x00" + client))
}

func (l *loginLimiter) locked(username, client string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	return l.pairs[pairKey(username, client)].lockedUntil.After(now) || l.clients[client].lockedUntil.After(now)
}

func (l *loginLimiter) failed(username, client string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	key := pairKey(username, client)
	l.pairs[key] = l.pairs[key].add(now, maxLoginFails)
	l.clients[client] = l.clients[client].add(now, maxClientFails)
	if len(l.pairs)+len(l.clients) > 10_000 {
		l.prune(now)
	}
}

// succeeded forgets the pair's failures; the client's count still expires on its own.
func (l *loginLimiter) succeeded(username, client string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.pairs, pairKey(username, client))
}

func (l *loginLimiter) prune(now time.Time) {
	stale := func(f failures) bool { return f.lockedUntil.Before(now) && now.Sub(f.since) > loginWindow }
	for key, f := range l.pairs {
		if stale(f) {
			delete(l.pairs, key)
		}
	}
	for key, f := range l.clients {
		if stale(f) {
			delete(l.clients, key)
		}
	}
}
