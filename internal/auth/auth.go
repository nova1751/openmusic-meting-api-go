package auth

import (
	"container/list"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	Required = "OPENMUSIC_AUTH_REQUIRED"
	Replay   = "OPENMUSIC_REPLAY"
	Busy     = "OPENMUSIC_AUTH_BUSY"

	window    = 60 * time.Second
	maxNonces = 100_000
)

var (
	accountID = regexp.MustCompile(`^acct_[A-Za-z0-9_-]{16,64}$`)
	nonce     = regexp.MustCompile(`^[A-Za-z0-9_-]{24}$`)
)

type claims struct {
	Version int    `json:"v"`
	Subject string `json:"sub"`
	Purpose string `json:"purpose"`
	Time    int64  `json:"ts"`
	Nonce   string `json:"nonce"`
}

type entry struct {
	key     [sha256.Size]byte
	expires time.Time
}

// Verifier implements the OpenMusic server-to-server contract for one server process.
type Verifier struct {
	requireAssertion  bool
	assertionSetting  func() bool
	hasToken          bool
	tokenHash         [sha256.Size]byte
	hasInternalToken  bool
	internalTokenHash [sha256.Size]byte
	now               func() time.Time

	mu          sync.Mutex
	seen        map[[sha256.Size]byte]struct{}
	order       list.List
	storedToken func(string) (string, bool)
	tokenUsed   func(string)
}

// SetAssertionSetting installs the live administrator setting before serving.
func (v *Verifier) SetAssertionSetting(read func() bool) {
	v.assertionSetting = read
}

func (v *Verifier) signedRequired() bool {
	if v.assertionSetting != nil {
		return v.assertionSetting()
	}
	return v.requireAssertion
}

// SetStoredTokens accepts tokens kept by the admin in addition to the
// configured one. lookup returns the stored token's id; used is called once
// for every request that a stored token authorises.
func (v *Verifier) SetStoredTokens(lookup func(token string) (id string, ok bool), used func(id string)) {
	v.storedToken, v.tokenUsed = lookup, used
}

// SetInternalToken registers an ephemeral in-process token (for example for
// sitegateway) without touching stored admin tokens. Must be called before serving.
func (v *Verifier) SetInternalToken(token string) {
	if token == "" {
		v.hasInternalToken = false
		return
	}
	v.hasInternalToken = true
	v.internalTokenHash = sha256.Sum256([]byte(token))
}

func New(token string, requireAssertion bool) *Verifier {
	v := &Verifier{
		requireAssertion: requireAssertion,
		hasToken:         token != "",
		now:              time.Now,
		seen:             make(map[[sha256.Size]byte]struct{}),
	}
	if v.hasToken {
		v.tokenHash = sha256.Sum256([]byte(token))
	}
	return v
}

func bearer(r *http.Request) string {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return ""
	}
	return strings.TrimSpace(token)
}

// PreflightResult carries the bearer check performed before reading a request
// body so VerifyPreflight does not hash and look up the token a second time.
type PreflightResult struct {
	token    string
	id       string
	required bool
	ok       bool
}

// OK reports whether the request passed bearer and header preflight checks.
func (p PreflightResult) OK() bool { return p.ok }

// CheckPreflight validates the bearer token and required headers once.
func (v *Verifier) CheckPreflight(r *http.Request) PreflightResult {
	required := v.signedRequired()
	token := bearer(r)
	if token == "" || len(token) > 1024 || required &&
		(r.Header.Get("X-OpenMusic-Assertion") == "" || r.Header.Get("X-OpenMusic-Signature") == "") {
		return PreflightResult{required: required}
	}
	digest := sha256.Sum256([]byte(token))
	if v.hasToken && subtle.ConstantTimeCompare(digest[:], v.tokenHash[:]) == 1 {
		return PreflightResult{token: token, required: required, ok: true}
	}
	if v.hasInternalToken && subtle.ConstantTimeCompare(digest[:], v.internalTokenHash[:]) == 1 {
		return PreflightResult{token: token, required: required, ok: true}
	}
	if v.storedToken != nil {
		if id, ok := v.storedToken(token); ok {
			return PreflightResult{token: token, id: id, required: required, ok: true}
		}
	}
	return PreflightResult{required: required}
}

// Preflight checks the bearer and required headers before a handler reads its body.
func (v *Verifier) Preflight(r *http.Request) bool {
	return v.CheckPreflight(r).ok
}

func (v *Verifier) used(id string) {
	if id != "" && v.tokenUsed != nil {
		v.tokenUsed(id)
	}
}

func (v *Verifier) Verify(r *http.Request, body []byte) string {
	return v.VerifyPreflight(r, body, v.CheckPreflight(r))
}

// VerifyPreflight completes signature and replay verification using a prior CheckPreflight.
func (v *Verifier) VerifyPreflight(r *http.Request, body []byte, pre PreflightResult) string {
	if !pre.ok {
		return Required
	}
	if !pre.required {
		v.used(pre.id)
		return ""
	}
	encoded := r.Header.Get("X-OpenMusic-Assertion")
	if len(encoded) > 768 || strings.ContainsAny(encoded, "\r\n") {
		return Required
	}
	data, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if err != nil {
		return Required
	}
	var c claims
	if json.Unmarshal(data, &c) != nil || c.Version != 1 || !nonce.MatchString(c.Nonce) {
		return Required
	}
	if !(c.Purpose == "account" && accountID.MatchString(c.Subject)) &&
		!(c.Purpose == "system" && c.Subject == "openmusic:system") {
		return Required
	}
	if c.Time < -9007199254740991 || c.Time > 9007199254740991 {
		return Required
	}
	signature := r.Header.Get("X-OpenMusic-Signature")
	if len(signature) != 43 {
		return Required
	}
	actual, err := base64.RawURLEncoding.Strict().DecodeString(signature)
	if err != nil {
		return Required
	}
	target := r.URL.EscapedPath()
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	digest := sha256.Sum256(body)
	token := pre.token
	mac := hmac.New(sha256.New, []byte(token))
	mac.Write([]byte(strings.Join([]string{
		encoded, strings.ToUpper(r.Method), target, hex.EncodeToString(digest[:]),
	}, "\n")))
	if !hmac.Equal(actual, mac.Sum(nil)) {
		return Required
	}

	v.mu.Lock()
	defer v.mu.Unlock()
	now := v.now()
	timestamp := time.Unix(c.Time, 0)
	if timestamp.Before(now.Add(-window)) || timestamp.After(now.Add(window)) {
		return Required
	}
	for front := v.order.Front(); front != nil; front = v.order.Front() {
		old := front.Value.(entry)
		if old.expires.After(now) {
			break
		}
		delete(v.seen, old.key)
		v.order.Remove(front)
	}
	key := sha256.Sum256([]byte(token + ":" + c.Nonce))
	if _, found := v.seen[key]; found {
		return Replay
	}
	if len(v.seen) >= maxNonces {
		return Busy
	}
	v.seen[key] = struct{}{}
	v.order.PushBack(entry{key: key, expires: now.Add(window * 2)})
	v.used(pre.id)
	return ""
}
