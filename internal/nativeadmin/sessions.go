package nativeadmin

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/nova1751/openmusic-meting-api-go/internal/adminapi"
	"github.com/nova1751/openmusic-meting-api-go/internal/kugou"
	"github.com/nova1751/openmusic-meting-api-go/internal/netease"
	"github.com/nova1751/openmusic-meting-api-go/internal/tencent"
)

const (
	sessionCookie      = "openmusic_admin"
	sessionCookiePath  = "/admin/api"
	legacyCookiePath   = "/admin"
	sessionLifetime    = 12 * time.Hour
	maxSessions        = 64
	maxSessionsPerUser = 8
)

var errTooManySessions = errors.New("too many sessions")

// session is the server-side state of one signed-in browser. Sessions live in
// memory: a restart signs everyone out and closes pending QR logins.
type session struct {
	key      [32]byte
	username string
	role     string
	csrf     string
	created  time.Time
	expires  time.Time

	// mu guards the interactive login state below.
	mu           sync.Mutex
	qr           *netease.QRSession
	kugouQR      *kugou.QRSession
	qqQR         *tencent.QRSession
	qrSaved      bool
	pendingTOTP  string
	totpAttempts int
}

// close releases pending QR sessions.
func (s *session) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clearQR()
}

func (s *session) clearQR() {
	if s.qqQR != nil {
		s.qqQR.Close()
		s.qqQR = nil
	}
	s.qr, s.kugouQR, s.qrSaved = nil, nil, false
}

type sessionStore struct {
	mu    sync.RWMutex
	byKey map[[32]byte]*session
}

func newSessionStore() *sessionStore {
	return &sessionStore{byKey: map[[32]byte]*session{}}
}

func randomToken(size int) (string, error) {
	b := make([]byte, size)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func equal(a, b string) bool {
	x, y := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(x[:], y[:]) == 1
}

func setSessionCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: token, Path: sessionCookiePath,
		MaxAge: int(sessionLifetime.Seconds()), Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode,
	})
	// Clear any legacy Path=/admin cookie from older releases so browsers never send duplicate cookies.
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Path: legacyCookiePath, MaxAge: -1,
		Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode,
	})
}

func clearSessionCookie(w http.ResponseWriter) {
	for _, p := range []string{sessionCookiePath, legacyCookiePath} {
		http.SetCookie(w, &http.Cookie{
			Name: sessionCookie, Path: p, MaxAge: -1,
			Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode,
		})
	}
}

// create starts a session and sets its cookie on w. Per-user eviction keeps a
// single account bounded, and non-admin eviction prevents low-privilege users
// from starving administrator logins.
func (st *sessionStore) create(w http.ResponseWriter, username, role string) (*session, error) {
	token, err := randomToken(32)
	if err != nil {
		return nil, err
	}
	csrf, err := randomToken(32)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	s := &session{
		key: sha256.Sum256([]byte(token)), username: username, role: role, csrf: csrf,
		created: now, expires: now.Add(sessionLifetime),
	}
	var evicted []*session
	st.mu.Lock()
	for key, other := range st.byKey {
		if now.After(other.expires) {
			delete(st.byKey, key)
			evicted = append(evicted, other)
		}
	}
	// Cap sessions per user by evicting that user's oldest session(s).
	for {
		var count int
		var oldestKey [32]byte
		var oldest *session
		for key, other := range st.byKey {
			if other.username != username {
				continue
			}
			count++
			if oldest == nil || other.created.Before(oldest.created) {
				oldest, oldestKey = other, key
			}
		}
		if count < maxSessionsPerUser || oldest == nil {
			break
		}
		delete(st.byKey, oldestKey)
		evicted = append(evicted, oldest)
	}
	if len(st.byKey) >= maxSessions {
		// Evict the oldest non-admin session first so regular users cannot lock out admins.
		var victimKey [32]byte
		var victim *session
		for key, other := range st.byKey {
			if other.role == string(adminapi.RoleAdmin) {
				continue
			}
			if victim == nil || other.created.Before(victim.created) {
				victim, victimKey = other, key
			}
		}
		if victim != nil && (role == string(adminapi.RoleAdmin) || victim.role != string(adminapi.RoleAdmin)) {
			delete(st.byKey, victimKey)
			evicted = append(evicted, victim)
		} else {
			st.mu.Unlock()
			for _, other := range evicted {
				go other.close()
			}
			return nil, errTooManySessions
		}
	}
	st.byKey[s.key] = s
	st.mu.Unlock()
	for _, other := range evicted {
		go other.close()
	}
	setSessionCookie(w, token)
	return s, nil
}

func (st *sessionStore) fromRequest(r *http.Request) *session {
	cookies := r.CookiesNamed(sessionCookie)
	if len(cookies) == 0 {
		return nil
	}
	now := time.Now()
	for _, cookie := range cookies {
		if len(cookie.Value) != 43 {
			continue
		}
		key := sha256.Sum256([]byte(cookie.Value))
		st.mu.RLock()
		s := st.byKey[key]
		if s == nil {
			st.mu.RUnlock()
			continue
		}
		if now.Before(s.expires) {
			st.mu.RUnlock()
			return s
		}
		st.mu.RUnlock()

		st.mu.Lock()
		s = st.byKey[key]
		var expired *session
		if s != nil && !time.Now().Before(s.expires) {
			delete(st.byKey, key)
			expired = s
		}
		st.mu.Unlock()
		if expired != nil {
			go expired.close()
		}
		if expired == nil && s != nil {
			return s
		}
	}
	return nil
}

// valid reports whether s has not been revoked since the request started.
func (st *sessionStore) valid(s *session) bool {
	st.mu.RLock()
	defer st.mu.RUnlock()
	return st.byKey[s.key] == s && time.Now().Before(s.expires)
}

func (st *sessionStore) end(w http.ResponseWriter, s *session) {
	st.mu.Lock()
	delete(st.byKey, s.key)
	st.mu.Unlock()
	s.close()
	clearSessionCookie(w)
}

// revoke ends every session of username except keep (which may be nil).
func (st *sessionStore) revoke(username string, keep *session) {
	st.mu.Lock()
	var ended []*session
	for key, s := range st.byKey {
		if s != keep && s.username == username {
			delete(st.byKey, key)
			ended = append(ended, s)
		}
	}
	st.mu.Unlock()
	for _, s := range ended {
		s.close()
	}
}

// replace revokes every session of oldUsername and issues a fresh session for
// newUsername in one atomic step so session.username stays immutable.
func (st *sessionStore) replace(w http.ResponseWriter, oldUsername, newUsername, role string) (*session, error) {
	token, err := randomToken(32)
	if err != nil {
		return nil, err
	}
	csrf, err := randomToken(32)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	next := &session{
		key: sha256.Sum256([]byte(token)), username: newUsername, role: role, csrf: csrf,
		created: now, expires: now.Add(sessionLifetime),
	}
	st.mu.Lock()
	var ended []*session
	for key, other := range st.byKey {
		if other.username == oldUsername || now.After(other.expires) {
			delete(st.byKey, key)
			ended = append(ended, other)
		}
	}
	st.byKey[next.key] = next
	st.mu.Unlock()
	for _, other := range ended {
		other.close()
	}
	setSessionCookie(w, token)
	return next, nil
}

// closeAll revokes every active session and releases pending QR listeners on shutdown.
func (st *sessionStore) closeAll() {
	st.mu.Lock()
	ended := make([]*session, 0, len(st.byKey))
	for key, s := range st.byKey {
		delete(st.byKey, key)
		ended = append(ended, s)
	}
	st.mu.Unlock()
	for _, s := range ended {
		s.close()
	}
}
