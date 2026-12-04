package nodeimport

import (
	"context"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nova1751/openmusic-meting-api-go/internal/music"
	"github.com/nova1751/openmusic-meting-api-go/internal/store"
)

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestImportNodeDirectory(t *testing.T) {
	dir := t.TempDir()
	nodeKey := make([]byte, 32)
	nodeKey[0] = 7
	write(t, dir, "cookie-encryption.key", hex.EncodeToString(nodeKey)+"\n")
	sealed, err := store.SealCredential(nodeKey, "acct1", "netease", "MUSIC_U=secret")
	if err != nil {
		t.Fatal(err)
	}
	write(t, dir, "users.json", `{
		"admin": {"username":"admin","password":"scrypt:v1:c0ffeeda000102030405060708090a0b:26ef","role":"admin","createdAt":1700000000000,"twoFactorEnabled":true,"twoFactorSecret":"JBSWY3DPEHPK3PXP","goAuthKey":"id:abc"},
		"modern": {"username":"modern","password":"scrypt$AQIDBAUGBwgJCgsMDQ4PEA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA","role":"user"},
		"old": {"password":"-5a3f","role":"user","createdAt":"2024-01-02T03:04:05Z"},
		"ghost": {"password":"x","role":"owner"}
	}`)
	write(t, dir, "go-admin-auth.json", `{"id:abc":{"salt":"c2FsdA","hash":"aGFzaA","iterations":310000}}`)
	write(t, dir, "cookies.json", `{
		"acct1": {"platform":"netease","cookie":"`+sealed+`","isActive":true,"isValid":true,"createdAt":1,"updatedAt":2,
			"userInfo":{"userId":123456789,"nickname":"listener","isVip":true}},
		"acct2": {"platform":"tencent","cookie":"uin=1; qqmusic_key=k","isActive":true,"source":"contribution",
			"contributionKey":"tencent:1","providerName":"fan","contributionToken":"revoke-token-value-123",
			"userInfo":{"userId":"1","svipType":2}}
	}`)
	write(t, dir, "api_tokens.json", `{"t1":{"name":"site","token":"plain-token-value-that-is-long-enough-0001","createdAt":5,"usageCount":3}}`)
	write(t, dir, "config.json", `{"adminPath":"/panel/","openmusicAuthEnabled":false,"monitorInterval":2,"fmPriorityCookieIds":{"netease":"acct1"},"webhookHeaders":{"X":"1"}}`)
	write(t, dir, "monitor_logs.json", `[{"timestamp":10,"type":"cookie_invalid","cookieId":"acct1","platform":"netease"}]`)

	snap, warnings, err := Read(Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Users) != 3 || len(warnings) != 2 {
		t.Fatalf("users %d warnings %q", len(snap.Users), warnings)
	}
	admin := snap.Users[0]
	if admin.PasswordHash != "$pbkdf2-sha256$i=310000$c2FsdA$aGFzaA" || admin.TOTPSecret == "" {
		t.Fatalf("admin password or 2FA not carried over: %+v", admin)
	}
	if snap.Users[1].Username != "modern" || !strings.HasPrefix(snap.Users[1].PasswordHash, "scrypt$") {
		t.Fatalf("modern scrypt$ user: %+v", snap.Users[1])
	}
	if snap.Users[2].PasswordHash != "$java-hashcode$-5a3f" || snap.Users[2].CreatedAt != 1704164645000 {
		t.Fatalf("legacy user: %+v", snap.Users[2])
	}
	if s := snap.Settings; s.AdminPath != "panel" || s.OpenMusicAuth || s.MonitorInterval != 60 || s.WebhookHeaders["X"] != "1" {
		t.Fatalf("settings: %+v", s)
	}

	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "meting.db"), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Import(context.Background(), snap); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	account, cookie, err := db.Credential(ctx, "acct1")
	if err != nil || cookie != "MUSIC_U=secret" || account.UpstreamUserID != "123456789" || !account.FMPriority || account.Membership != music.VIP {
		t.Fatalf("netease account: %+v %q %v", account, cookie, err)
	}
	shared, err := db.Account(ctx, "acct2")
	if err != nil || shared.Source != "contribution" || shared.Membership != music.SVIP || shared.Contributor != "fan" {
		t.Fatalf("contribution: %+v %v", shared, err)
	}
	if err := db.RevokeContribution(ctx, store.HashToken("revoke-token-value-123")); err != nil {
		t.Fatalf("revocation token lost: %v", err)
	}
	if id, err := db.TokenID(ctx, "plain-token-value-that-is-long-enough-0001"); err != nil || id != "t1" {
		t.Fatalf("token: %q %v", id, err)
	}
	if events, _ := db.MonitorEvents(ctx, 10, 0); len(events) != 1 || events[0].AccountID != "acct1" {
		t.Fatalf("events: %+v", events)
	}
	if source, _ := db.Meta(ctx, "imported_from"); source != dir {
		t.Fatalf("import not recorded: %q", source)
	}
	if err := db.Import(ctx, snap); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("second import accepted: %v", err)
	}
}

func TestImportNeedsTheOriginalKey(t *testing.T) {
	dir := t.TempDir()
	sealed, _ := store.SealCredential(make([]byte, 32), "a", "netease", "MUSIC_U=x")
	write(t, dir, "cookies.json", `{"a":{"platform":"netease","cookie":"`+sealed+`","isActive":true}}`)
	if _, _, err := Read(Options{Dir: dir}); err == nil {
		t.Fatal("sealed cookies imported without a key")
	}
	wrong := make([]byte, 32)
	wrong[0] = 1
	if _, _, err := Read(Options{Dir: dir, Key: wrong}); err == nil {
		t.Fatal("sealed cookies imported with the wrong key")
	}
	if _, _, err := Read(Options{Dir: dir, Key: make([]byte, 32)}); err != nil {
		t.Fatal(err)
	}
}

func TestImportKeepsOneAccountPerUpstreamUser(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "cookies.json", `{
		"shared": {"platform":"netease","cookie":"MUSIC_U=shared","isActive":true,"isValid":true,"createdAt":1,"updatedAt":9,
			"source":"contribution","contributionKey":"netease:42","contributionToken":"revoke-token-value-123",
			"userInfo":{"userId":42,"isVip":true}},
		"admin": {"platform":"netease","cookie":"MUSIC_U=admin","isActive":true,"isValid":true,"createdAt":1,"updatedAt":2,
			"userInfo":{"userId":42,"isVip":true}},
		"stale": {"platform":"netease","cookie":"MUSIC_U=stale","isActive":true,"isValid":false,"createdAt":1,"updatedAt":20,
			"userInfo":{"userId":7}},
		"fresh": {"platform":"netease","cookie":"MUSIC_U=fresh","isActive":true,"isValid":true,"createdAt":1,"updatedAt":3,
			"userInfo":{"userId":7}},
		"expired-admin": {"platform":"netease","cookie":"MUSIC_U=expired","isActive":true,"isValid":false,"createdAt":1,"updatedAt":30,
			"userInfo":{"userId":9}},
		"working-share": {"platform":"netease","cookie":"MUSIC_U=working","isActive":true,"isValid":true,"createdAt":1,"updatedAt":4,
			"source":"contribution","contributionKey":"netease:9","contributionToken":"revoke-token-value-456",
			"userInfo":{"userId":9}}
	}`)
	write(t, dir, "config.json", `{"fmPriorityCookieIds":{"netease":"shared"}}`)
	snap, warnings, err := Read(Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]store.ImportedAccount{}
	for _, a := range snap.Accounts {
		ids[a.ID] = a
	}
	// A working contribution beats an expired operator login.
	if len(ids) != 3 || ids["admin"].ID == "" || ids["fresh"].ID == "" || ids["working-share"].ID == "" || len(warnings) != 3 {
		t.Fatalf("kept %v, warnings %q", ids, warnings)
	}
	if !ids["admin"].FMPriority {
		t.Fatal("FM priority of the dropped duplicate should move to the kept account")
	}
	s, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "meting.db"), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Import(context.Background(), snap); err != nil {
		t.Fatalf("import into a database with unique upstream users: %v", err)
	}
}
