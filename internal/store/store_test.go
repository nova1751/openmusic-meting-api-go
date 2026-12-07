package store

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/nova1751/openmusic-meting-api-go/internal/music"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	key := make([]byte, 32)
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "test.db"), key)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestOpenIsIdempotentAndPrivate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "meting.db")
	key := make([]byte, 32)
	for range 2 {
		s, err := Open(context.Background(), path, key)
		if err != nil {
			t.Fatal(err)
		}
		if got := s.Settings(); got.AdminPath != "admin" || !got.OpenMusicAuth || got.MonitorInterval != 60 {
			t.Fatalf("unexpected defaults: %+v", got)
		}
		_ = s.Close()
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("database mode %v, %v", info.Mode(), err)
	}
}

func TestOpenRejectsAnotherKey(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "meting.db")
	key, other := make([]byte, 32), make([]byte, 32)
	other[0] = 1
	s, err := Open(ctx, path, key)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SaveAccount(ctx, NewAccount{Platform: "netease", Cookie: "MUSIC_U=one", Profile: &Profile{UserID: "1", Membership: music.VIP}}); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	if _, err := Open(ctx, path, other); !errors.Is(err, ErrKeyMismatch) {
		t.Fatalf("open with another key: %v", err)
	}

	// Databases from before the check are verified against a stored credential.
	s, err = Open(ctx, path, key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, "DELETE FROM meta WHERE key = ?", keyCheckMeta); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	if _, err := Open(ctx, path, other); !errors.Is(err, ErrKeyMismatch) {
		t.Fatalf("legacy database with another key: %v", err)
	}
	s, err = Open(ctx, path, key)
	if err != nil {
		t.Fatalf("legacy database with its key: %v", err)
	}
	_ = s.Close()
}

func TestUsersKeepAnAdministrator(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	if _, err := s.CreateUser(ctx, User{Username: "root", Role: "admin", PasswordHash: "x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateUser(ctx, User{Username: "root", Role: "user", PasswordHash: "x"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate user: %v", err)
	}
	if _, err := s.UpdateUser(ctx, "root", func(u *User) error { u.Role = "user"; return nil }); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("demoted last admin: %v", err)
	}
	if err := s.DeleteUser(ctx, "root"); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("deleted last admin: %v", err)
	}
	if _, err := s.CreateUser(ctx, User{Username: "guest", Role: "user", PasswordHash: "x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateUser(ctx, "guest", func(u *User) error { u.Username = "root"; return nil }); !errors.Is(err, ErrConflict) {
		t.Fatalf("rename onto existing user: %v", err)
	}
	if err := s.UseTOTPStep(ctx, "guest", 10); err != nil {
		t.Fatal(err)
	}
	if err := s.UseTOTPStep(ctx, "guest", 10); !errors.Is(err, ErrStale) {
		t.Fatalf("replayed TOTP step accepted: %v", err)
	}
}

func TestAccountsLifecycle(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	profile := &Profile{UserID: "42", Nickname: "listener", Membership: music.VIP}
	first, created, err := s.SaveAccount(ctx, NewAccount{Platform: "netease", Cookie: "MUSIC_U=one", Note: "scan", CreatedBy: "root", Profile: profile})
	if err != nil || !created || first.Valid == nil || !*first.Valid || first.Membership != music.VIP {
		t.Fatalf("save: %+v %v %v", first, created, err)
	}
	version := s.AccountsVersion()
	again, created, err := s.SaveAccount(ctx, NewAccount{Platform: "netease", Cookie: "MUSIC_U=two", Note: "other", Profile: profile})
	if err != nil || created || again.ID != first.ID || again.Note != "scan" || s.AccountsVersion() == version {
		t.Fatalf("re-login should update the same account: %+v %v %v", again, created, err)
	}
	if _, cookie, err := s.Credential(ctx, first.ID); err != nil || cookie != "MUSIC_U=two" {
		t.Fatalf("credential %q %v", cookie, err)
	}
	stale := "MUSIC_U=one"
	if _, err := s.UpdateAccount(ctx, first.ID, AccountPatch{IfCookie: &stale, Check: &CheckResult{Error: "expired"}}); !errors.Is(err, ErrStale) {
		t.Fatalf("conditional update ignored a changed cookie: %v", err)
	}
	enable := true
	if _, err := s.UpdateAccount(ctx, first.ID, AccountPatch{FMPriority: &enable}); err != nil {
		t.Fatal(err)
	}
	contribution, _, err := s.SaveAccount(ctx, NewAccount{Platform: "netease", Cookie: "MUSIC_U=shared",
		Profile: &Profile{UserID: "7", Membership: music.SVIP}, Contribution: &Contribution{Key: "netease:7", Contributor: "fan", RevokeTokenHash: HashToken("revoke")}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateAccount(ctx, contribution.ID, AccountPatch{FMPriority: &enable}); err != nil {
		t.Fatal(err)
	}
	if a, _ := s.Account(ctx, first.ID); a.FMPriority {
		t.Fatal("two FM priority accounts on one platform")
	}
	pool, err := s.PlaybackAccounts(ctx)
	if err != nil || len(pool["netease"]) != 2 || pool["netease"][0].Cookie != "MUSIC_U=shared" || !pool["netease"][0].FMPriority {
		t.Fatalf("playback order: %+v %v", pool, err)
	}
	if _, err := s.UpdateAccount(ctx, contribution.ID, AccountPatch{Check: &CheckResult{Error: "expired"}}); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.Contributions(ctx, 10); len(list) != 0 {
		t.Fatal("invalid contribution listed")
	}
	if err := s.RevokeContribution(ctx, HashToken("revoke")); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteAccount(ctx, contribution.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoked contribution still stored: %v", err)
	}
}

func TestTokensAreHashedAndCounted(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	token, secret, err := s.CreateToken(ctx, "site", "root")
	if err != nil || len(secret) < 32 {
		t.Fatal(err)
	}
	id, err := s.TokenID(ctx, secret)
	if err != nil || id != token.ID {
		t.Fatalf("lookup %q %v", id, err)
	}
	s.RecordTokenUse(id)
	s.RecordTokenUse(id)
	if err := s.FlushTokenUsage(ctx); err != nil {
		t.Fatal(err)
	}
	tokens, err := s.Tokens(ctx)
	if err != nil || len(tokens) != 1 || tokens[0].UsageCount != 2 || tokens[0].LastUsedAt == nil {
		t.Fatalf("usage not stored: %+v %v", tokens, err)
	}
	if err := s.DeleteToken(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TokenID(ctx, secret); !errors.Is(err, ErrNotFound) {
		t.Fatal("deleted token still valid")
	}
}

func TestTokenCacheAndConcurrentPlaybackReads(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	created, secret, err := s.CreateToken(ctx, "hot", "root")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.TokenID(ctx, secret); err != nil || got != created.ID {
		t.Fatalf("warm lookup: %q %v", got, err)
	}
	// Remove the row behind the store's back without bumping tokensVersion to
	// prove hot lookups are served from memory without touching SQLite.
	if _, err := s.db.ExecContext(ctx, "DELETE FROM api_tokens WHERE id = ?", created.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := s.TokenID(ctx, secret); err != nil || got != created.ID {
		t.Fatalf("expected memory cache hit, got %q %v", got, err)
	}
	// Creating another token bumps tokensVersion and refreshes the cache from SQLite.
	second, secondSecret, err := s.CreateToken(ctx, "hot-2", "root")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.TokenID(ctx, secret); !errors.Is(err, ErrNotFound) {
		t.Fatal("cache was not invalidated after version bump")
	}
	if got, err := s.TokenID(ctx, secondSecret); err != nil || got != second.ID {
		t.Fatalf("second lookup: %q %v", got, err)
	}

	if _, _, err := s.SaveAccount(ctx, NewAccount{Platform: "netease", Cookie: "MUSIC_U=race", Profile: &Profile{UserID: "9", Membership: music.VIP}}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 20 {
				got, err := s.CachedPlaybackAccounts(ctx)
				if err != nil || len(got["netease"]) != 1 {
					t.Errorf("concurrent CachedPlaybackAccounts: %+v %v", got, err)
				}
			}
		})
	}
	wg.Wait()
}

func TestSettingsAndEvents(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	if _, err := s.UpdateSettings(ctx, func(v *Settings) error { v.MonitorInterval = 2; return nil }); err == nil {
		t.Fatal("constraint did not reject an interval below 5 minutes")
	}
	if err := s.SetSiteGatewayConfig(ctx, "{invalid"); err == nil {
		t.Fatal("constraint did not reject invalid site_gateway JSON")
	}
	if err := s.SetSiteGatewayConfig(ctx, `{"origins":["https://blog.example"]}`); err != nil {
		t.Fatalf("SetSiteGatewayConfig: %v", err)
	}
	if got, err := s.SiteGatewayConfig(ctx); err != nil || got != `{"origins":["https://blog.example"]}` {
		t.Fatalf("SiteGatewayConfig = %q %v", got, err)
	}
	updated, err := s.UpdateSettings(ctx, func(v *Settings) error {
		v.WebhookHeaders = map[string]string{"X-Key": "1"}
		v.OpenMusicAuth = false
		return nil
	})
	if err != nil || s.Settings().OpenMusicAuth || s.Settings().WebhookHeaders["X-Key"] != "1" || updated.OpenMusicAuth {
		t.Fatalf("settings not cached: %v", err)
	}
	for range MonitorEventLimit + 5 {
		if err := s.AddMonitorEvent(ctx, MonitorEvent{Type: "check_complete"}); err != nil {
			t.Fatal(err)
		}
	}
	events, err := s.MonitorEvents(ctx, 1000, 0)
	if err != nil || len(events) != MonitorEventLimit || events[0].ID < events[1].ID {
		t.Fatalf("retention: %d %v", len(events), err)
	}
	backup := filepath.Join(t.TempDir(), "copy.db")
	if err := s.Backup(ctx, backup); err != nil {
		t.Fatal(err)
	}
	copy, err := Open(ctx, backup, make([]byte, 32))
	if err != nil || copy.Settings().OpenMusicAuth {
		t.Fatalf("backup unreadable: %v", err)
	}
	_ = copy.Close()
}

func TestCredentialSealing(t *testing.T) {
	key := make([]byte, 32)
	sealed, err := SealCredential(key, "a", "netease", "MUSIC_U=x")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OpenCredential(key, "b", "netease", sealed); err == nil {
		t.Fatal("credential opened under another account id")
	}
	if plain, err := OpenCredential(key, "a", "netease", sealed); err != nil || plain != "MUSIC_U=x" {
		t.Fatalf("round trip: %q %v", plain, err)
	}
	keyFile := filepath.Join(t.TempDir(), "key")
	created, err := LoadOrCreateKeyFile(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadOrCreateKeyFile(keyFile)
	if err != nil || string(created) != string(loaded) {
		t.Fatal("key file not reused")
	}
}

func TestPlaybackSkipsUndecryptableAccounts(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	s.SetLogger(slog.New(slog.DiscardHandler))
	good, _, err := s.SaveAccount(ctx, NewAccount{Platform: "netease", Cookie: "MUSIC_U=good", Profile: &Profile{UserID: "1", Membership: music.VIP}})
	if err != nil {
		t.Fatal(err)
	}
	bad, _, err := s.SaveAccount(ctx, NewAccount{Platform: "tencent", Cookie: "uin=2", Profile: &Profile{UserID: "2", Membership: music.VIP}})
	if err != nil {
		t.Fatal(err)
	}
	// A credential sealed for another account fails authentication.
	if _, err := s.db.ExecContext(ctx, "UPDATE accounts SET credential = (SELECT credential FROM accounts WHERE id = ?) WHERE id = ?", good.ID, bad.ID); err != nil {
		t.Fatal(err)
	}
	accounts, err := s.PlaybackAccounts(ctx)
	if err != nil {
		t.Fatalf("one unreadable row failed the whole set: %v", err)
	}
	if len(accounts["netease"]) != 1 || len(accounts["tencent"]) != 0 {
		t.Fatalf("accounts %+v", accounts)
	}
}

func TestSecretsSealedAtRestAndLegacyReadable(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	if _, err := s.CreateUser(ctx, User{Username: "alice", Role: "admin", PasswordHash: "h", TOTPSecret: "JBSWY3DPEHPK3PXP"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateSettings(ctx, func(v *Settings) error {
		v.WebhookURL = "https://hooks.example/secret?token=abc"
		v.WebhookHeaders = map[string]string{"Authorization": "Bearer secret-token"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var rawTOTP, rawURL, rawHeaders string
	if err := s.db.QueryRowContext(ctx, "SELECT totp_secret FROM users WHERE username = 'alice'").Scan(&rawTOTP); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRowContext(ctx, "SELECT webhook_url, webhook_headers FROM settings WHERE id = 1").Scan(&rawURL, &rawHeaders); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(rawTOTP, sealedPrefix) || !strings.HasPrefix(rawURL, sealedPrefix) || !strings.Contains(rawHeaders, sealedPrefix) {
		t.Fatalf("expected sealed secrets in SQLite: totp=%q url=%q headers=%q", rawTOTP, rawURL, rawHeaders)
	}
	if strings.Contains(rawTOTP+rawURL+rawHeaders, "JBSWY3DPEHPK3PXP") || strings.Contains(rawURL+rawHeaders, "secret-token") {
		t.Fatalf("plaintext secret leaked in raw SQLite rows")
	}
	u, err := s.User(ctx, "alice")
	if err != nil || u.TOTPSecret != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("unsealed user: %+v %v", u, err)
	}
	// Legacy plaintext rows remain readable without migration.
	if _, err := s.db.ExecContext(ctx, `UPDATE users SET totp_secret = 'LEGACYSECRET' WHERE username = 'alice'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE settings SET webhook_url = 'https://legacy.example', webhook_headers = '{"X-Old":"1"}' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if err := s.reloadSettings(ctx); err != nil {
		t.Fatal(err)
	}
	u, err = s.User(ctx, "alice")
	if err != nil || u.TOTPSecret != "LEGACYSECRET" {
		t.Fatalf("legacy TOTP read failed: %+v %v", u, err)
	}
	cfg := s.Settings()
	if cfg.WebhookURL != "https://legacy.example" || cfg.WebhookHeaders["X-Old"] != "1" {
		t.Fatalf("legacy settings read failed: %+v", cfg)
	}
}
