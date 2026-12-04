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

	"github.com/nova1751/openmusic-meting-api-go/internal/kugou"
	"github.com/nova1751/openmusic-meting-api-go/internal/netease"
	"github.com/nova1751/openmusic-meting-api-go/internal/qishui"
	"github.com/nova1751/openmusic-meting-api-go/internal/tencent"
)

const (
	sessionCookie   = "openmusic_admin"
	sessionLifetime = 12 * time.Hour
	maxSessions     = 32
)

var errTooManySessions = errors.New("too many sessions")

// session is the server-side state of one signed-in browser. Sessions live in
// memory: a restart signs everyone out and closes pending QR logins.
type session struct {
	key      [32]byte
	username string
	role     string
	csrf     string
	expires  time.Time

	// mu guards the interactive login state below.
	mu              sync.Mutex
	qr              *netease.QRSession
	kugouQR         *kugou.QRSession
	qqQR            *tencent.QRSession
	qishuiQR        *qishui.QRSession
	qishuiVerifyKey string
	qrSaved         bool
	qqWindow        *tencent.VerificationWindow
	qqWindowID      string
	pendingTOTP     string
	totpAttempts    int
}

// close releases browser windows and QR sessions.
func (s *session) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clearQR()
	if s.qqWindow != nil {
		s.qqWindow.Close()
		s.qqWindow = nil
	}
}

func (s *session) clearQR() {
	s.qishuiVerifyKey = ""
	if s.qishuiQR != nil {
		s.qishuiQR.Close()
		s.qishuiQR = nil
	}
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

// create starts a session and sets its cookie on w.
func (st *sessionStore) create(w http.ResponseWriter, username, role string) (*session, error) {
	token, err := randomToken(32)
	if err != nil {
		return nil, err
	}
	csrf, err := randomToken(32)
	if err != nil {
		return nil, err
	}
	s := &session{key: sha256.Sum256([]byte(token)), username: username, role: role, csrf: csrf, expires: time.Now().Add(sessionLifetime)}
	st.mu.Lock()
	for key, other := range st.byKey {
		if time.Now().After(other.expires) {
			delete(st.byKey, key)
			go other.close()
		}
	}
	if len(st.byKey) >= maxSessions {
		st.mu.Unlock()
		return nil, errTooManySessions
	}
	st.byKey[s.key] = s
	st.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, Path: "/admin", MaxAge: int(sessionLifetime.Seconds()),
		Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	return s, nil
}

func (st *sessionStore) fromRequest(r *http.Request) *session {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil || len(cookie.Value) != 43 {
		return nil
	}
	key := sha256.Sum256([]byte(cookie.Value))
	now := time.Now()
	st.mu.RLock()
	s := st.byKey[key]
	if s == nil {
		st.mu.RUnlock()
		return nil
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
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Path: "/admin", MaxAge: -1, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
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
	next := &session{key: sha256.Sum256([]byte(token)), username: newUsername, role: role, csrf: csrf, expires: time.Now().Add(sessionLifetime)}
	st.mu.Lock()
	var ended []*session
	now := time.Now()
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
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, Path: "/admin", MaxAge: int(sessionLifetime.Seconds()),
		Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	return next, nil
}

func (st *sessionStore) all() []*session {
	st.mu.RLock()
	defer st.mu.RUnlock()
	now := time.Now()
	list := make([]*session, 0, len(st.byKey))
	for _, s := range st.byKey {
		if now.Before(s.expires) {
			list = append(list, s)
		}
	}
	return list
}
