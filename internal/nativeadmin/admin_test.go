package nativeadmin

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nova1751/openmusic-meting-api-go/internal/adminapi"
	"github.com/nova1751/openmusic-meting-api-go/internal/auth"
	"github.com/nova1751/openmusic-meting-api-go/internal/music"
	"github.com/nova1751/openmusic-meting-api-go/internal/netease"
	"github.com/nova1751/openmusic-meting-api-go/internal/store"
)

const origin = "https://music.example"

// nodeScrypt is "local-fixture-password" hashed the way the Node service did.
const nodeScrypt = "scrypt:v1:c0ffeeda000102030405060708090a0b:26ef5fa358e08cb2dd3ca904a6c8d9700273dc7f1115eac69e670524bb9633fc"

func newTestAdmin(t *testing.T) (*Admin, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(context.Background(), filepath.Join(dir, "meting.db"), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.CreateUser(context.Background(), store.User{Username: "admin", Role: "admin", PasswordHash: nodeScrypt}); err != nil {
		t.Fatal(err)
	}
	kugou := func(_ context.Context, cookie string) (music.AccountProfile, error) {
		if strings.Contains(cookie, "expired") {
			return music.AccountProfile{}, music.ErrAccountInvalid
		}
		return music.AccountProfile{UserID: "u1", Nickname: "fixture", IsVIP: true, CanPlayVIP: true}, nil
	}
	admin, err := New(Options{Store: db, DataDir: dir, Origin: origin, Netease: netease.New(http.DefaultClient, 0),
		Validators: map[string]music.AccountValidator{"kugou": kugou}})
	if err != nil {
		t.Fatal(err)
	}
	return admin, db
}

// client is a browser with one session cookie.
type client struct {
	t      *testing.T
	admin  *Admin
	cookie *http.Cookie
	csrf   string
	// forwardedFor is the X-Forwarded-For value the reverse proxy would add.
	forwardedFor string
}

func (c *client) do(method, path string, body any) *httptest.ResponseRecorder {
	c.t.Helper()
	var reader *strings.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		reader = strings.NewReader(string(data))
	} else {
		reader = strings.NewReader("")
	}
	req := httptest.NewRequest(method, origin+path, reader)
	req.Header.Set("Origin", origin)
	if c.forwardedFor != "" {
		req.Header.Set("X-Forwarded-For", c.forwardedFor)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.cookie != nil {
		req.AddCookie(c.cookie)
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	w := httptest.NewRecorder()
	c.admin.ServeHTTP(w, req)
	return w
}

func decode[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(w.Body.Bytes(), &value); err != nil {
		t.Fatalf("HTTP %d: %s", w.Code, w.Body)
	}
	return value
}

func login(t *testing.T, admin *Admin, username, password, code string) *client {
	t.Helper()
	c := &client{t: t, admin: admin}
	w := c.do(http.MethodPost, "/admin/api/session", adminapi.LoginRequest{Username: username, Password: password, Code: code})
	if w.Code != http.StatusOK {
		t.Fatalf("login %s: %d %s", username, w.Code, w.Body)
	}
	response := decode[adminapi.LoginResponse](t, w)
	if response.Session == nil {
		t.Fatalf("login %s returned no session: %s", username, w.Body)
	}
	c.cookie, c.csrf = w.Result().Cookies()[0], response.Session.CSRF
	return c
}

func expect(t *testing.T, w *httptest.ResponseRecorder, status int) {
	t.Helper()
	if w.Code != status {
		t.Fatalf("want HTTP %d, got %d: %s", status, w.Code, w.Body)
	}
}

func totpCode(secret string, at time.Time) string {
	key, _ := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(at.Unix()/30))
	mac := hmac.New(sha1.New, key)
	mac.Write(counter[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 15
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[offset:offset+4])&0x7fffffff)%1_000_000)
}

func TestLoginUpgradesImportedHashAndGuardsRequests(t *testing.T) {
	admin, db := newTestAdmin(t)
	anonymous := &client{t: t, admin: admin}
	expect(t, anonymous.do(http.MethodPost, "/admin/api/session", adminapi.LoginRequest{Username: "admin", Password: "wrong-password"}), http.StatusUnauthorized)
	expect(t, anonymous.do(http.MethodGet, "/admin/api/session", nil), http.StatusUnauthorized)
	expect(t, anonymous.do(http.MethodGet, "/admin/api/nothing-here", nil), http.StatusNotFound)
	expect(t, anonymous.do(http.MethodPut, "/admin/api/session", nil), http.StatusMethodNotAllowed)

	c := login(t, admin, "admin", "local-fixture-password", "")
	if u, _ := db.User(context.Background(), "admin"); !strings.HasPrefix(u.PasswordHash, "$argon2id$") || u.LastLoginAt == nil {
		t.Fatalf("Node hash was not upgraded: %+v", u)
	}
	login(t, admin, "admin", "local-fixture-password", "")

	csrf := c.csrf
	c.csrf = "forged"
	expect(t, c.do(http.MethodPost, "/admin/api/tokens", adminapi.CreateTokenRequest{Name: "x"}), http.StatusForbidden)
	c.csrf = csrf
	req := httptest.NewRequest(http.MethodPost, origin+"/admin/api/tokens", strings.NewReader(`{"name":"x"}`))
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(c.cookie)
	req.Header.Set("X-CSRF-Token", c.csrf)
	w := httptest.NewRecorder()
	admin.ServeHTTP(w, req)
	expect(t, w, http.StatusForbidden)

	expect(t, c.do(http.MethodDelete, "/admin/api/session", nil), http.StatusNoContent)
	expect(t, c.do(http.MethodGet, "/admin/api/session", nil), http.StatusUnauthorized)
}

func TestLoginLocksAfterRepeatedFailures(t *testing.T) {
	admin, _ := newTestAdmin(t)
	anonymous := &client{t: t, admin: admin}
	for range maxLoginFails {
		anonymous.do(http.MethodPost, "/admin/api/session", adminapi.LoginRequest{Username: "admin", Password: "wrong-password"})
	}
	expect(t, anonymous.do(http.MethodPost, "/admin/api/session", adminapi.LoginRequest{Username: "admin", Password: "local-fixture-password"}), http.StatusUnauthorized)
}

func TestOrdinaryUserAndTwoFactor(t *testing.T) {
	admin, _ := newTestAdmin(t)
	root := login(t, admin, "admin", "local-fixture-password", "")
	expect(t, root.do(http.MethodPost, "/admin/api/users", adminapi.CreateUserRequest{Username: "guest", Password: "guest-password", Role: adminapi.RoleUser}), http.StatusCreated)
	expect(t, root.do(http.MethodPost, "/admin/api/users", adminapi.CreateUserRequest{Username: "guest", Password: "guest-password", Role: adminapi.RoleUser}), http.StatusConflict)

	guest := login(t, admin, "guest", "guest-password", "")
	expect(t, guest.do(http.MethodGet, "/admin/api/tokens", nil), http.StatusForbidden)
	status := decode[adminapi.TwoFactorStatus](t, guest.do(http.MethodGet, "/admin/api/profile/2fa", nil))
	if status.Enabled {
		t.Fatal("2FA enabled for a new user")
	}

	setup := decode[adminapi.TwoFactorSetup](t, guest.do(http.MethodPost, "/admin/api/profile/2fa/setup", nil))
	expect(t, guest.do(http.MethodGet, "/admin/api/profile/2fa/qr", nil), http.StatusOK)
	expect(t, guest.do(http.MethodPost, "/admin/api/profile/2fa/enable", adminapi.EnableTwoFactorRequest{Code: "000000"}), http.StatusBadRequest)
	expect(t, guest.do(http.MethodPost, "/admin/api/profile/2fa/enable", adminapi.EnableTwoFactorRequest{Password: "wrong-password", Code: "000000"}), http.StatusForbidden)
	expect(t, guest.do(http.MethodPost, "/admin/api/profile/2fa/enable", adminapi.EnableTwoFactorRequest{Password: "guest-password", Code: "000000"}), http.StatusBadRequest)
	// Enabling consumes the current step, so the next login needs a later code.
	expect(t, guest.do(http.MethodPost, "/admin/api/profile/2fa/enable", adminapi.EnableTwoFactorRequest{Password: "guest-password", Code: totpCode(setup.Secret, time.Now().Add(-30*time.Second))}), http.StatusNoContent)

	anonymous := &client{t: t, admin: admin}
	needCode := decode[adminapi.LoginResponse](t, anonymous.do(http.MethodPost, "/admin/api/session", adminapi.LoginRequest{Username: "guest", Password: "guest-password"}))
	if !needCode.Require2FA || needCode.Session != nil {
		t.Fatalf("login skipped 2FA: %+v", needCode)
	}
	code := totpCode(setup.Secret, time.Now())
	login(t, admin, "guest", "guest-password", code)
	replay := anonymous.do(http.MethodPost, "/admin/api/session", adminapi.LoginRequest{Username: "guest", Password: "guest-password", Code: code})
	expect(t, replay, http.StatusUnauthorized)

	expect(t, guest.do(http.MethodPut, "/admin/api/profile/password", adminapi.ChangePasswordRequest{CurrentPassword: "wrong", NewPassword: "new-guest-password"}), http.StatusForbidden)
	expect(t, guest.do(http.MethodGet, "/admin/api/session", nil), http.StatusOK)
}

func TestUsersKeepAnAdministrator(t *testing.T) {
	admin, _ := newTestAdmin(t)
	root := login(t, admin, "admin", "local-fixture-password", "")
	expect(t, root.do(http.MethodPatch, "/admin/api/users/admin", map[string]string{"role": "user"}), http.StatusBadRequest)
	expect(t, root.do(http.MethodDelete, "/admin/api/users/admin", nil), http.StatusBadRequest)
	expect(t, root.do(http.MethodPatch, "/admin/api/users/admin", map[string]string{"password": "another-password"}), http.StatusBadRequest)
	expect(t, root.do(http.MethodGet, "/admin/api/session", nil), http.StatusOK)

	expect(t, root.do(http.MethodPost, "/admin/api/users", adminapi.CreateUserRequest{Username: "second", Password: "second-password", Role: adminapi.RoleAdmin}), http.StatusCreated)
	second := login(t, admin, "second", "second-password", "")
	expect(t, root.do(http.MethodPatch, "/admin/api/users/second", map[string]string{"role": "user"}), http.StatusOK)
	expect(t, second.do(http.MethodGet, "/admin/api/session", nil), http.StatusUnauthorized)
	users := decode[[]adminapi.User](t, root.do(http.MethodGet, "/admin/api/users", nil))
	if len(users) != 2 || strings.Contains(fmt.Sprint(users), "argon2") {
		t.Fatalf("users: %+v", users)
	}
}

func TestTokensWorkWithTheVerifier(t *testing.T) {
	admin, db := newTestAdmin(t)
	root := login(t, admin, "admin", "local-fixture-password", "")
	created := decode[adminapi.CreateTokenResponse](t, root.do(http.MethodPost, "/admin/api/tokens", adminapi.CreateTokenRequest{Name: "site"}))
	verifier := auth.New("", false)
	verifier.SetStoredTokens(func(token string) (string, bool) {
		id, err := db.TokenID(context.Background(), token)
		return id, err == nil
	}, db.RecordTokenUse)
	req := httptest.NewRequest(http.MethodGet, "https://music.example/test", nil)
	req.Header.Set("Authorization", "Bearer "+created.Secret)
	if code := verifier.Verify(req, nil); code != "" {
		t.Fatalf("created token rejected: %s", code)
	}
	if err := db.FlushTokenUsage(context.Background()); err != nil {
		t.Fatal(err)
	}
	list := root.do(http.MethodGet, "/admin/api/tokens", nil)
	tokens := decode[[]adminapi.Token](t, list)
	if len(tokens) != 1 || tokens[0].UsageCount != 1 || strings.Contains(list.Body.String(), created.Secret) {
		t.Fatalf("listing: %s", list.Body)
	}
	expect(t, root.do(http.MethodPatch, "/admin/api/tokens/"+created.Token.ID, adminapi.UpdateTokenRequest{Name: " "}), http.StatusBadRequest)
	expect(t, root.do(http.MethodPatch, "/admin/api/tokens/"+created.Token.ID, adminapi.UpdateTokenRequest{Name: "renamed"}), http.StatusOK)
	expect(t, root.do(http.MethodDelete, "/admin/api/tokens/"+created.Token.ID, nil), http.StatusNoContent)
	if verifier.Verify(req, nil) != auth.Required {
		t.Fatal("deleted token still accepted")
	}
}

func TestAccountsAndSettings(t *testing.T) {
	useUIFixture(t)
	admin, _ := newTestAdmin(t)
	root := login(t, admin, "admin", "local-fixture-password", "")
	expect(t, root.do(http.MethodPost, "/admin/api/accounts", adminapi.CreateAccountRequest{Platform: "kugou", Cookie: "nonsense"}), http.StatusBadRequest)
	expect(t, root.do(http.MethodPost, "/admin/api/accounts", adminapi.CreateAccountRequest{Platform: "kugou", Cookie: "token=expired; userid=1"}), http.StatusBadRequest)
	created := root.do(http.MethodPost, "/admin/api/accounts", adminapi.CreateAccountRequest{Platform: "kugou", Cookie: "token=abc; userid=1", Note: "main"})
	expect(t, created, http.StatusCreated)
	account := decode[adminapi.Account](t, created)
	if account.Valid == nil || !*account.Valid || account.Membership != adminapi.MembershipVIP || account.Nickname != "fixture" {
		t.Fatalf("account: %+v", account)
	}
	if strings.Contains(created.Body.String(), "abc") {
		t.Fatal("cookie exposed to the browser")
	}
	again := root.do(http.MethodPost, "/admin/api/accounts", adminapi.CreateAccountRequest{Platform: "kugou", Cookie: "token=def; userid=1"})
	expect(t, again, http.StatusOK)

	path := "/admin/api/accounts/" + account.ID
	fm := true
	updated := decode[adminapi.Account](t, root.do(http.MethodPatch, path, adminapi.UpdateAccountRequest{FMPriority: &fm}))
	if !updated.FMPriority {
		t.Fatal("FM priority not set")
	}
	off := false
	updated = decode[adminapi.Account](t, root.do(http.MethodPatch, path, adminapi.UpdateAccountRequest{Active: &off}))
	if updated.Active || updated.FMPriority {
		t.Fatalf("deactivated account kept FM priority: %+v", updated)
	}
	expect(t, root.do(http.MethodPatch, path, adminapi.UpdateAccountRequest{FMPriority: &fm}), http.StatusBadRequest)
	expired := "token=expired; userid=1"
	expect(t, root.do(http.MethodPatch, path, adminapi.UpdateAccountRequest{Cookie: &expired, SkipValidation: true}), http.StatusOK)
	verified := decode[adminapi.Account](t, root.do(http.MethodPost, path+"/verify", nil))
	if verified.Valid == nil || *verified.Valid {
		t.Fatalf("expired cookie verified: %+v", verified)
	}
	expect(t, root.do(http.MethodPost, path+"/refresh", nil), http.StatusBadRequest)
	expect(t, root.do(http.MethodDelete, path, nil), http.StatusNoContent)
	expect(t, root.do(http.MethodDelete, path, nil), http.StatusNotFound)

	expect(t, root.do(http.MethodPatch, "/admin/api/settings", map[string]string{"adminPath": "api"}), http.StatusBadRequest)
	expect(t, root.do(http.MethodPatch, "/admin/api/settings", map[string]string{"qishuiSignerUrl": "ftp://x"}), http.StatusBadRequest)
	settings := decode[adminapi.Settings](t, root.do(http.MethodPatch, "/admin/api/settings", map[string]string{"adminPath": "/panel/"}))
	if settings.AdminPath != "panel" || !admin.PagePath("/panel") || admin.PagePath("/admin") {
		t.Fatalf("admin path not applied: %+v", settings)
	}
	page := root.do(http.MethodGet, "/panel", nil)
	if page.Code != http.StatusOK || !strings.Contains(page.Header().Get("Content-Security-Policy"), "nonce-") {
		t.Fatalf("page: %d %v", page.Code, page.Header())
	}
	interval := 2
	expect(t, root.do(http.MethodPatch, "/admin/api/monitor", adminapi.UpdateMonitorRequest{Interval: &interval}), http.StatusBadRequest)
	expect(t, root.do(http.MethodPatch, "/admin/api/webhook", map[string]string{"url": "http://127.0.0.1/hook"}), http.StatusBadRequest)
	headers := map[string]string{"X-Key": "1"}
	webhook := decode[adminapi.Webhook](t, root.do(http.MethodPatch, "/admin/api/webhook", adminapi.UpdateWebhookRequest{Headers: &headers}))
	if webhook.Headers["X-Key"] != "1" {
		t.Fatalf("webhook: %+v", webhook)
	}
}
