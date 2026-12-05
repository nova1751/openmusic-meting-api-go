package nativeadmin

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nova1751/openmusic-meting-api-go/internal/adminapi"
	"github.com/nova1751/openmusic-meting-api-go/internal/music"
	"github.com/nova1751/openmusic-meting-api-go/internal/netease"
	"github.com/nova1751/openmusic-meting-api-go/internal/store"
	"golang.org/x/crypto/scrypt"
)

func TestClientAddress(t *testing.T) {
	for _, tc := range []struct{ header, forwarded, realIP, want string }{
		{"X-Forwarded-For", "203.0.113.9, 198.51.100.7", "", "198.51.100.7"},
		{"X-Real-Ip", "", "198.51.100.8", "198.51.100.8"},
		// An untrusted header is ignored even when present.
		{"X-Real-Ip", "198.51.100.66", "198.51.100.8", "198.51.100.8"},
		{"X-Forwarded-For", "", "198.51.100.8", "127.0.0.1"},
		{"", "198.51.100.7", "198.51.100.8", "127.0.0.1"},
		{"X-Forwarded-For", "spoofed, not-an-ip", "", "127.0.0.1"},
		{"X-Forwarded-For", "2001:db8:1:2:3:4:5:6", "", "2001:db8:1:2::/64"},
		{"X-Forwarded-For", "::ffff:192.0.2.4", "", "192.0.2.4"},
	} {
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		r.RemoteAddr = "127.0.0.1:5000"
		if tc.forwarded != "" {
			r.Header.Set("X-Forwarded-For", tc.forwarded)
		}
		if tc.realIP != "" {
			r.Header.Set("X-Real-IP", tc.realIP)
		}
		if got := clientAddress(r, tc.header); got != tc.want {
			t.Errorf("%+v: got %s", tc, got)
		}
	}
}

func TestLoginLockoutIsPerClient(t *testing.T) {
	admin, _ := newTestAdmin(t)
	admin.ClientIPHeader = "X-Forwarded-For"
	wrong := adminapi.LoginRequest{Username: "admin", Password: "wrong-password"}
	right := adminapi.LoginRequest{Username: "admin", Password: "local-fixture-password"}

	attacker := &client{t: t, admin: admin, forwardedFor: "203.0.113.1"}
	for range maxLoginFails {
		expect(t, attacker.do(http.MethodPost, "/admin/api/session", wrong), http.StatusUnauthorized)
	}
	expect(t, attacker.do(http.MethodPost, "/admin/api/session", right), http.StatusUnauthorized)
	// The administrator signs in from elsewhere while the attacker is locked out.
	owner := &client{t: t, admin: admin, forwardedFor: "198.51.100.2"}
	expect(t, owner.do(http.MethodPost, "/admin/api/session", right), http.StatusOK)

	// Guessing many usernames locks the client itself.
	scanner := &client{t: t, admin: admin, forwardedFor: "203.0.113.50"}
	for i := range maxClientFails {
		scanner.do(http.MethodPost, "/admin/api/session", adminapi.LoginRequest{Username: "user" + string(rune('a'+i)), Password: "wrong-password"})
	}
	expect(t, scanner.do(http.MethodPost, "/admin/api/session", right), http.StatusUnauthorized)

	// Locks expire.
	admin.logins.now = func() time.Time { return time.Now().Add(lockout + time.Minute) }
	expect(t, attacker.do(http.MethodPost, "/admin/api/session", right), http.StatusOK)
}

func TestOriginComparisonIsCanonical(t *testing.T) {
	admin, _ := newTestAdmin(t)
	admin.origin, _ = canonicalOrigin("https://Music.Example:443")
	send := func(originHeader string) int {
		req := httptest.NewRequest(http.MethodPost, origin+"/admin/api/session",
			strings.NewReader(`{"username":"admin","password":"local-fixture-password"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", originHeader)
		w := httptest.NewRecorder()
		admin.ServeHTTP(w, req)
		return w.Code
	}
	for _, accepted := range []string{"https://music.example", "https://MUSIC.example:443"} {
		if code := send(accepted); code != http.StatusOK {
			t.Errorf("%s: HTTP %d", accepted, code)
		}
	}
	for _, rejected := range []string{"https://music.example:8443", "http://music.example", "null", ""} {
		if code := send(rejected); code != http.StatusForbidden {
			t.Errorf("%s: HTTP %d, want 403", rejected, code)
		}
	}
}

func TestCancelQR(t *testing.T) {
	admin, _ := newTestAdmin(t)
	root := login(t, admin, "admin", "local-fixture-password", "")
	expect(t, root.do(http.MethodDelete, "/admin/api/qr", nil), http.StatusNoContent)
	expect(t, root.do(http.MethodDelete, "/admin/api/qr", nil), http.StatusNoContent)
	expect(t, root.do(http.MethodPost, "/admin/api/qr/poll", nil), http.StatusNotFound)
	root.csrf = "forged"
	expect(t, root.do(http.MethodDelete, "/admin/api/qr", nil), http.StatusForbidden)
}

func TestQishuiQRRejectedAndBrowserRoutesRemoved(t *testing.T) {
	admin, _ := newTestAdmin(t)
	root := login(t, admin, "admin", "local-fixture-password", "")
	expect(t, root.do(http.MethodPost, "/admin/api/qr", map[string]string{"platform": "qishui"}), http.StatusBadRequest)
	expect(t, root.do(http.MethodPost, "/admin/api/accounts/a1/challenge", nil), http.StatusNotFound)
	expect(t, root.do(http.MethodGet, "/admin/api/accounts/a1/challenge/frame", nil), http.StatusNotFound)
	expect(t, root.do(http.MethodPost, "/admin/api/accounts/a1/challenge/pointer", nil), http.StatusNotFound)
	expect(t, root.do(http.MethodDelete, "/admin/api/accounts/a1/challenge", nil), http.StatusNotFound)
	expect(t, root.do(http.MethodGet, "/admin/qr/verify/abc", nil), http.StatusNotFound)
}

func TestCheckNowRunsInTheBackground(t *testing.T) {
	admin, db := newTestAdmin(t)
	root := login(t, admin, "admin", "local-fixture-password", "")
	expect(t, root.do(http.MethodPost, "/admin/api/monitor/check", nil), http.StatusServiceUnavailable)

	release := make(chan struct{})
	admin.Validators["kugou"] = func(ctx context.Context, _ string) (music.AccountProfile, error) {
		select {
		case <-release:
		case <-ctx.Done():
			return music.AccountProfile{}, ctx.Err()
		}
		return music.AccountProfile{UserID: "u1", IsVIP: true, CanPlayVIP: true}, nil
	}
	if _, _, err := db.SaveAccount(context.Background(), store.NewAccount{Platform: "kugou", Cookie: "token=abc; userid=1"}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { admin.RunMonitor(ctx); close(stopped) }()
	waitFor(t, func() bool {
		admin.monitor.mu.Lock()
		defer admin.monitor.mu.Unlock()
		return admin.monitor.runCtx != nil
	})

	expect(t, root.do(http.MethodPost, "/admin/api/monitor/check", nil), http.StatusAccepted)
	if status := decode[adminapi.MonitorStatus](t, root.do(http.MethodGet, "/admin/api/monitor/status", nil)); !status.Checking {
		t.Fatal("status does not report the started check")
	}
	expect(t, root.do(http.MethodPost, "/admin/api/monitor/check", nil), http.StatusConflict)
	close(release)
	waitFor(t, func() bool {
		return !decode[adminapi.MonitorStatus](t, root.do(http.MethodGet, "/admin/api/monitor/status", nil)).Checking
	})
	events := decode[[]adminapi.MonitorEvent](t, root.do(http.MethodGet, "/admin/api/monitor/events", nil))
	if len(events) == 0 || events[0].Type != "check_complete" {
		t.Fatalf("events: %+v", events)
	}
	cancel()
	<-stopped
}

func waitFor(t *testing.T, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestLengthLimitsCountCharacters(t *testing.T) {
	admin, _ := newTestAdmin(t)
	root := login(t, admin, "admin", "local-fixture-password", "")
	note := strings.Repeat("备", maxNote)
	created := root.do(http.MethodPost, "/admin/api/accounts", adminapi.CreateAccountRequest{Platform: "kugou", Cookie: "token=abc; userid=1", Note: note})
	expect(t, created, http.StatusCreated)
	long := note + "备"
	path := "/admin/api/accounts/" + decode[adminapi.Account](t, created).ID
	expect(t, root.do(http.MethodPatch, path, adminapi.UpdateAccountRequest{Note: &long}), http.StatusBadRequest)

	expect(t, root.do(http.MethodPost, "/admin/api/tokens", adminapi.CreateTokenRequest{Name: strings.Repeat("令", maxTokenName)}), http.StatusCreated)
	expect(t, root.do(http.MethodPost, "/admin/api/tokens", adminapi.CreateTokenRequest{Name: strings.Repeat("令", maxTokenName+1)}), http.StatusBadRequest)

	name := strings.Repeat("用", maxUsername)
	expect(t, root.do(http.MethodPost, "/admin/api/users", adminapi.CreateUserRequest{Username: name, Password: "guest-password", Role: adminapi.RoleUser}), http.StatusCreated)
	login(t, admin, name, "guest-password", "")
}

func TestVerifyRejectsAnotherAccountsUser(t *testing.T) {
	admin, _ := newTestAdmin(t)
	root := login(t, admin, "admin", "local-fixture-password", "")
	expect(t, root.do(http.MethodPost, "/admin/api/accounts", adminapi.CreateAccountRequest{Platform: "kugou", Cookie: "token=abc; userid=1"}), http.StatusCreated)
	unchecked := decode[adminapi.Account](t, root.do(http.MethodPost, "/admin/api/accounts",
		adminapi.CreateAccountRequest{Platform: "kugou", Cookie: "token=zzz; userid=2", SkipValidation: true}))
	// The fixture validator reports the same upstream user for every cookie.
	expect(t, root.do(http.MethodPost, "/admin/api/accounts/"+unchecked.ID+"/verify", nil), http.StatusConflict)
	dupCookie := "token=dup; userid=3"
	expect(t, root.do(http.MethodPatch, "/admin/api/accounts/"+unchecked.ID, adminapi.UpdateAccountRequest{Cookie: &dupCookie}), http.StatusConflict)
}

func TestContributionsAndRevocation(t *testing.T) {
	admin, _ := newTestAdmin(t)
	call := func(path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		admin.Contributions(w, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)), []byte(body))
		return w
	}
	share := `{"platform":"kugou","cookie":"token=abc; userid=1","providerName":"fan","revokeToken":"revoke-token-value-123"}`
	expect(t, call("/admin/contribute", share), http.StatusOK)
	list := call("/admin/contributions", "")
	if !strings.Contains(list.Body.String(), `"providerName":"fan"`) || strings.Contains(list.Body.String(), "abc") {
		t.Fatalf("listing: %s", list.Body)
	}
	expect(t, call("/admin/contributions/revoke", `{"revokeToken":"revoke-token-value-123"}`), http.StatusOK)
	expect(t, call("/admin/contributions/revoke", `{"revokeToken":"revoke-token-value-123"}`), http.StatusNotFound)

	// A contribution for an account the operator manages is refused.
	root := login(t, admin, "admin", "local-fixture-password", "")
	expect(t, root.do(http.MethodPost, "/admin/api/accounts", adminapi.CreateAccountRequest{Platform: "kugou", Cookie: "token=def; userid=1"}), http.StatusCreated)
	expect(t, call("/admin/contribute", share), http.StatusConflict)
}

func TestBackupsCopyOnlyAKeyInsideTheDataDirectory(t *testing.T) {
	for _, inside := range []bool{true, false} {
		dir := t.TempDir()
		keyDir := dir
		if !inside {
			keyDir = t.TempDir()
		}
		keyFile := filepath.Join(keyDir, "cookie-encryption.key")
		if err := os.WriteFile(keyFile, []byte("key\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		db, err := store.Open(context.Background(), filepath.Join(dir, "meting.db"), make([]byte, 32))
		if err != nil {
			t.Fatal(err)
		}
		admin, err := New(Options{Store: db, DataDir: dir, KeyFile: keyFile, Origin: origin, Netease: netease.New(http.DefaultClient, 0)})
		if err != nil {
			t.Fatal(err)
		}
		if err := admin.backup(context.Background()); err != nil {
			t.Fatal(err)
		}
		_ = db.Close()
		snapshots, _ := filepath.Glob(filepath.Join(dir, "backups", "*", "meting.db"))
		keys, _ := filepath.Glob(filepath.Join(dir, "backups", "*", "cookie-encryption.key"))
		if len(snapshots) != 1 || (len(keys) == 1) != inside {
			t.Errorf("key inside data dir %v: snapshots %v, keys %v", inside, snapshots, keys)
		}
	}
}

func TestVerifyNodeScryptBase64AndLegacyImportCompat(t *testing.T) {
	salt := []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	key, err := scrypt.Key([]byte("node-modern-password"), salt, 16384, 8, 1, 64)
	if err != nil {
		t.Fatal(err)
	}
	stored := "scrypt$" + base64.RawURLEncoding.EncodeToString(salt) + "$" + base64.RawURLEncoding.EncodeToString(key)

	for _, hash := range []string{stored, "$java-hashcode$" + stored} {
		ok, rehash := verifyPassword("node-modern-password", hash)
		if !ok || !rehash {
			t.Fatalf("hash %q: got ok=%v rehash=%v, want true, true", hash[:24], ok, rehash)
		}
		if ok, _ := verifyPassword("wrong-password", hash); ok {
			t.Fatalf("hash %q accepted wrong password", hash[:24])
		}
	}
	for _, malformed := range []string{"scrypt$short$hash", "scrypt$a$b$c", "$java-hashcode$scrypt$bad$hash"} {
		if ok, _ := verifyPassword("node-modern-password", malformed); ok {
			t.Fatalf("malformed hash %q accepted", malformed)
		}
	}
}

func TestRenameUsernameAndBackupEndpoints(t *testing.T) {
	admin, _ := newTestAdmin(t)
	root := login(t, admin, "admin", "local-fixture-password", "")
	otherSession := login(t, admin, "admin", "local-fixture-password", "")

	// Create another user so collisions and admin-side rename can be tested.
	expect(t, root.do(http.MethodPost, "/admin/api/users", adminapi.CreateUserRequest{
		Username: "helper", Password: "helper-password", Role: adminapi.RoleUser,
	}), http.StatusCreated)
	helperClient := login(t, admin, "helper", "helper-password", "")

	// Validation and collision guards on self-rename.
	expect(t, root.do(http.MethodPut, "/admin/api/profile/username", adminapi.ChangeUsernameRequest{
		NewUsername: "admin", CurrentPassword: "local-fixture-password",
	}), http.StatusBadRequest)
	expect(t, root.do(http.MethodPut, "/admin/api/profile/username", adminapi.ChangeUsernameRequest{
		NewUsername: "owner", CurrentPassword: "wrong-password",
	}), http.StatusForbidden)
	expect(t, root.do(http.MethodPut, "/admin/api/profile/username", adminapi.ChangeUsernameRequest{
		NewUsername: "helper", CurrentPassword: "local-fixture-password",
	}), http.StatusConflict)

	// Self-rename via /users/{self} is rejected to ensure session/CSRF rotation.
	selfRename := "owner"
	expect(t, root.do(http.MethodPatch, "/admin/api/users/admin", adminapi.UpdateUserRequest{Username: &selfRename}), http.StatusBadRequest)

	// Successful self-rename rotates session cookie and CSRF and revokes other sessions.
	res := root.do(http.MethodPut, "/admin/api/profile/username", adminapi.ChangeUsernameRequest{
		NewUsername: "owner", CurrentPassword: "local-fixture-password",
	})
	expect(t, res, http.StatusOK)
	nextSession := decode[adminapi.Session](t, res)
	if nextSession.Username != "owner" || nextSession.CSRF == "" || nextSession.CSRF == root.csrf {
		t.Fatalf("unexpected rotated session: %+v", nextSession)
	}
	root.cookie, root.csrf = res.Result().Cookies()[0], nextSession.CSRF
	expect(t, root.do(http.MethodGet, "/admin/api/session", nil), http.StatusOK)
	expect(t, otherSession.do(http.MethodGet, "/admin/api/session", nil), http.StatusUnauthorized)
	login(t, admin, "owner", "local-fixture-password", "")

	// Admin-side rename of another user revokes that user's sessions and checks collisions.
	expect(t, root.do(http.MethodPatch, "/admin/api/users/helper", adminapi.UpdateUserRequest{Username: &selfRename}), http.StatusConflict)
	renamedHelper := "assistant"
	expect(t, root.do(http.MethodPatch, "/admin/api/users/helper", adminapi.UpdateUserRequest{Username: &renamedHelper}), http.StatusOK)
	expect(t, helperClient.do(http.MethodGet, "/admin/api/session", nil), http.StatusUnauthorized)
	login(t, admin, "assistant", "helper-password", "")

	// Backup status and manual backup trigger.
	initial := decode[adminapi.BackupStatus](t, root.do(http.MethodGet, "/admin/api/backups", nil))
	if initial.Count != 0 || initial.MaxKept != backupsKept || initial.LatestAt != nil {
		t.Fatalf("initial backup status: %+v", initial)
	}
	triggered := decode[adminapi.BackupStatus](t, root.do(http.MethodPost, "/admin/api/backups", nil))
	if triggered.Count != 1 || triggered.LatestAt == nil {
		t.Fatalf("after manual backup: %+v", triggered)
	}
}

func TestConcurrentBackupsAndParallelMonitorChecks(t *testing.T) {
	admin, db := newTestAdmin(t)

	// Concurrent backups serialize safely and produce distinct timestamped folders.
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if err := admin.backup(context.Background()); err != nil {
				t.Errorf("concurrent backup failed: %v", err)
			}
		})
	}
	wg.Wait()
	entries, err := os.ReadDir(filepath.Join(admin.DataDir, "backups"))
	if err != nil || len(entries) != 4 {
		t.Fatalf("expected 4 distinct backups, got %d %v", len(entries), err)
	}

	// Parallel monitor checks execute up to monitorConcurrency simultaneously.
	for i := range monitorConcurrency {
		cookie := fmt.Sprintf("token=par-%d; userid=%d", i, i+1)
		if _, _, err := db.SaveAccount(context.Background(), store.NewAccount{
			Platform: "kugou",
			Cookie:   cookie,
			Profile:  &store.Profile{UserID: fmt.Sprintf("u%d", i+1), Nickname: "n", Membership: music.VIP},
		}); err != nil {
			t.Fatal(err)
		}
	}
	var arrived atomic.Int32
	allArrived := make(chan struct{})
	admin.Validators["kugou"] = func(ctx context.Context, _ string) (music.AccountProfile, error) {
		if int(arrived.Add(1)) == monitorConcurrency {
			close(allArrived)
		}
		select {
		case <-allArrived:
			return music.AccountProfile{UserID: "u1", Nickname: "n", IsVIP: true, CanPlayVIP: true}, nil
		case <-ctx.Done():
			return music.AccountProfile{}, ctx.Err()
		}
	}
	checkCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := admin.runCheck(checkCtx); err != nil {
		t.Fatalf("parallel check did not complete concurrently: %v", err)
	}
}

func TestOverviewEndpointAggregatesDashboardState(t *testing.T) {
	admin, db := newTestAdmin(t)
	// Unauthenticated request is rejected.
	unauth := httptest.NewRecorder()
	admin.ServeHTTP(unauth, httptest.NewRequest(http.MethodGet, origin+"/admin/api/overview", nil))
	expect(t, unauth, http.StatusUnauthorized)

	root := login(t, admin, "admin", "local-fixture-password", "")
	expect(t, root.do(http.MethodPost, "/admin/api/accounts", adminapi.CreateAccountRequest{
		Platform: "kugou", Cookie: "token=ov-1; userid=101", Note: "overview-test",
	}), http.StatusCreated)
	expect(t, root.do(http.MethodPost, "/admin/api/tokens", adminapi.CreateTokenRequest{Name: "overview-tok"}), http.StatusCreated)
	expect(t, root.do(http.MethodPost, "/admin/api/users", adminapi.CreateUserRequest{
		Username: "viewer", Password: "viewer-password", Role: adminapi.RoleUser,
	}), http.StatusCreated)
	if err := db.AddMonitorEvent(context.Background(), store.MonitorEvent{
		Type: "check_complete", Note: "overview event",
	}); err != nil {
		t.Fatal(err)
	}

	// Non-admin users cannot access /admin/api/overview.
	viewer := login(t, admin, "viewer", "viewer-password", "")
	expect(t, viewer.do(http.MethodGet, "/admin/api/overview", nil), http.StatusForbidden)

	// Admin receives all 8 dashboard sections in one round-trip.
	res := root.do(http.MethodGet, "/admin/api/overview", nil)
	expect(t, res, http.StatusOK)
	ov := decode[adminapi.OverviewResponse](t, res)
	if len(ov.Accounts) != 1 || ov.Accounts[0].Note != "overview-test" {
		t.Fatalf("accounts: %+v", ov.Accounts)
	}
	if len(ov.Tokens) != 1 || ov.Tokens[0].Name != "overview-tok" {
		t.Fatalf("tokens: %+v", ov.Tokens)
	}
	if len(ov.Users) != 2 {
		t.Fatalf("users: %+v", ov.Users)
	}
	if len(ov.MonitorEvents) != 1 || ov.MonitorEvents[0].Note != "overview event" {
		t.Fatalf("monitor events: %+v", ov.MonitorEvents)
	}
	if ov.Challenges == nil || ov.TwoFactor.Enabled {
		t.Fatalf("challenges/2fa: %+v %+v", ov.Challenges, ov.TwoFactor)
	}
}

func TestSecurityHardeningV09(t *testing.T) {
	// 1. Login limiter bounds maps under distributed flood and locks TOTP per username.
	limiter := newLoginLimiter()
	for i := range maxLimiterEntries + 500 {
		limiter.failed("victim", fmt.Sprintf("203.0.113.%d", i))
	}
	if len(limiter.pairs) > maxLimiterEntries || len(limiter.clients) > maxLimiterEntries {
		t.Fatalf("limiter grew past cap: pairs=%d clients=%d", len(limiter.pairs), len(limiter.clients))
	}
	for range maxTOTPFails {
		limiter.failedTOTP("alice")
	}
	if !limiter.lockedTOTP("alice") {
		t.Fatal("expected per-username TOTP lock after repeated failures")
	}
	limiter.succeeded("alice", "198.51.100.1")
	if limiter.lockedTOTP("alice") {
		t.Fatal("expected TOTP lock cleared after successful login")
	}

	// 2. RoleUser sessions cannot starve RoleAdmin logins, and session cookies scope to /admin/api.
	st := newSessionStore()
	for i := range maxSessions + 10 {
		w := httptest.NewRecorder()
		if _, err := st.create(w, fmt.Sprintf("user-%d", i), string(adminapi.RoleUser)); err != nil {
			t.Fatalf("user %d create failed: %v", i, err)
		}
	}
	adminRec := httptest.NewRecorder()
	if _, err := st.create(adminRec, "root", string(adminapi.RoleAdmin)); err != nil {
		t.Fatalf("admin login starved by regular users: %v", err)
	}
	var gotAPIPath bool
	for _, c := range adminRec.Result().Cookies() {
		if c.Name == sessionCookie && c.MaxAge > 0 && c.Path == sessionCookiePath {
			gotAPIPath = true
		}
	}
	if !gotAPIPath {
		t.Fatalf("session cookie not scoped to %s: %v", sessionCookiePath, adminRec.Result().Cookies())
	}

	// 3. Webhook SSRF blocklist covers 0.0.0.0/8, Alibaba metadata, NAT64, 6to4, and loopback.
	for _, blocked := range []string{"0.0.0.1", "100.100.100.200", "169.254.169.254", "64:ff9b::169.254.169.254", "2002::1", "127.0.0.1", "::1"} {
		ip := netip.MustParseAddr(blocked)
		if webhookIP(ip, false) || webhookIP(ip, true) {
			t.Fatalf("restricted IP %s was allowed by webhookIP", blocked)
		}
	}
	// 4. sanitizeURLError strips secret paths/queries from webhook errors.
	target, _ := url.Parse("https://hooks.example/secret/path?access_token=topsecret")
	sanitized := sanitizeURLError(target, &url.Error{Op: "Post", URL: target.String(), Err: errors.New("connection refused")})
	if strings.Contains(sanitized.Error(), "topsecret") || strings.Contains(sanitized.Error(), "/secret/path") {
		t.Fatalf("webhook secret leaked in error: %s", sanitized)
	}

	// 5. Security headers and forbidden webhook header validation.
	admin, _ := newTestAdmin(t)
	root := login(t, admin, "admin", "local-fixture-password", "")
	res := root.do(http.MethodGet, "/admin/api/session", nil)
	expect(t, res, http.StatusOK)
	for header, want := range map[string]string{
		"X-Frame-Options":              "DENY",
		"Cross-Origin-Opener-Policy":   "same-origin",
		"Cross-Origin-Resource-Policy": "same-origin",
		"Content-Security-Policy":      defaultPolicy,
	} {
		if got := res.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
	expect(t, root.do(http.MethodPatch, "/admin/api/webhook", map[string]any{
		"headers": map[string]string{"Host": "evil.example"},
	}), http.StatusBadRequest)
	expect(t, root.do(http.MethodPatch, "/admin/api/webhook", map[string]any{
		"headers": map[string]string{"X-Test": "bad\r\nInjected: 1"},
	}), http.StatusBadRequest)
}
