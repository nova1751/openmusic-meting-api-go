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
	// maxTOTPFails wrong 2FA codes after a valid password lock TOTP for that username.
	maxTOTPFails = 5
	loginWindow  = 15 * time.Minute
	lockout      = 15 * time.Minute
	// passwordChecks bounds concurrent password hashing (about 19 MiB each).
	passwordChecks = 4

	maxLimiterEntries = 10_000
	pruneInterval     = 30 * time.Second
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
// Once a password succeeds, TOTP failures are also bounded per username to
// prevent distributed IP-rotating brute force without exposing unauthenticated DoS.
type loginLimiter struct {
	mu        sync.Mutex
	pairs     map[[32]byte]failures
	clients   map[string]failures
	totp      map[string]failures
	lastPrune time.Time
	now       func() time.Time
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{
		pairs:   map[[32]byte]failures{},
		clients: map[string]failures{},
		totp:    map[string]failures{},
		now:     time.Now,
	}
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

func (l *loginLimiter) lockedTOTP(username string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.totp[username].lockedUntil.After(l.now())
}

func (l *loginLimiter) failed(username, client string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	key := pairKey(username, client)
	l.pairs[key] = l.pairs[key].add(now, maxLoginFails)
	l.clients[client] = l.clients[client].add(now, maxClientFails)
	l.maintainLocked(now)
}

func (l *loginLimiter) failedTOTP(username string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.totp[username] = l.totp[username].add(now, maxTOTPFails)
	l.maintainLocked(now)
}

// succeeded forgets the pair's failures; the client's count still expires on its own.
func (l *loginLimiter) succeeded(username, client string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.pairs, pairKey(username, client))
	delete(l.totp, username)
}

func (l *loginLimiter) maintainLocked(now time.Time) {
	if len(l.pairs) <= maxLimiterEntries && len(l.clients) <= maxLimiterEntries && len(l.totp) <= maxLimiterEntries {
		return
	}
	if now.Sub(l.lastPrune) >= pruneInterval {
		l.prune(now)
		l.lastPrune = now
	}
	evictExcess(l.pairs, maxLimiterEntries, now)
	evictExcess(l.clients, maxLimiterEntries, now)
	evictExcess(l.totp, maxLimiterEntries, now)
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
	for key, f := range l.totp {
		if stale(f) {
			delete(l.totp, key)
		}
	}
}

// evictExcess bounds a failure map in O(N) only when saturated, preferring
// unlocked entries so active lockouts are preserved while preventing O(N^2) stalls.
func evictExcess[K comparable](m map[K]failures, limit int, now time.Time) {
	if len(m) <= limit {
		return
	}
	target := limit - limit/4
	for key, f := range m {
		if len(m) <= target {
			return
		}
		if !f.lockedUntil.After(now) {
			delete(m, key)
		}
	}
	for key := range m {
		if len(m) <= target {
			return
		}
		delete(m, key)
	}
}
