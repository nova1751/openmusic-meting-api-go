package store

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"github.com/nova1751/openmusic-meting-api-go/internal/music"
)

func contribution(user, revoke string) NewAccount {
	return NewAccount{Platform: "netease", Cookie: "MUSIC_U=" + revoke, Note: "shared", CreatedBy: "fan",
		Profile:      &Profile{UserID: user, Membership: music.VIP},
		Contribution: &Contribution{Key: "netease:" + user, Contributor: "fan", RevokeTokenHash: HashToken(revoke)}}
}

func TestOneAccountPerUpstreamUser(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)

	// A contribution for an account the operator manages is refused.
	admin, _, err := s.SaveAccount(ctx, NewAccount{Platform: "netease", Cookie: "MUSIC_U=admin", CreatedBy: "root",
		Profile: &Profile{UserID: "1", Membership: music.VIP}})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SaveAccount(ctx, contribution("1", "revoke-one")); !errors.Is(err, ErrAdminOwned) {
		t.Fatalf("contribution over an operator account: %v", err)
	}
	if _, cookie, _ := s.Credential(ctx, admin.ID); cookie != "MUSIC_U=admin" {
		t.Fatalf("refused contribution changed the credential to %q", cookie)
	}

	// A repeated contribution updates the same account and its revocation token.
	first, created, err := s.SaveAccount(ctx, contribution("2", "revoke-two"))
	if err != nil || !created {
		t.Fatalf("first contribution: %v %v", created, err)
	}
	again, created, err := s.SaveAccount(ctx, contribution("2", "revoke-three"))
	if err != nil || created || again.ID != first.ID {
		t.Fatalf("repeated contribution: %+v %v %v", again, created, err)
	}
	if err := s.RevokeContribution(ctx, HashToken("revoke-two")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("replaced revocation token still works: %v", err)
	}

	// An operator login takes the shared account over; the contributor can no longer revoke it.
	owned, created, err := s.SaveAccount(ctx, NewAccount{Platform: "netease", Cookie: "MUSIC_U=scan", CreatedBy: "root",
		Profile: &Profile{UserID: "2", Membership: music.VIP}})
	if err != nil || created || owned.ID != first.ID || owned.Source != "admin" || owned.ContributionKey != "" ||
		owned.Contributor != "" || owned.CreatedBy != "root" {
		t.Fatalf("operator login over a contribution: %+v %v %v", owned, created, err)
	}
	if err := s.RevokeContribution(ctx, HashToken("revoke-three")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("contributor revoked an operator account: %v", err)
	}
	if accounts, _ := s.Accounts(ctx); len(accounts) != 2 {
		t.Fatalf("%d accounts stored, want 2", len(accounts))
	}
}

func TestCheckRejectsAnotherAccountsUser(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	if _, _, err := s.SaveAccount(ctx, NewAccount{Platform: "netease", Cookie: "MUSIC_U=one", Profile: &Profile{UserID: "1", Membership: music.VIP}}); err != nil {
		t.Fatal(err)
	}
	unchecked, _, err := s.SaveAccount(ctx, NewAccount{Platform: "netease", Cookie: "MUSIC_U=two"})
	if err != nil {
		t.Fatal(err)
	}
	check := &CheckResult{Profile: &Profile{UserID: "1", Membership: music.VIP}}
	if _, err := s.UpdateAccount(ctx, unchecked.ID, AccountPatch{Check: check}); !errors.Is(err, ErrDuplicateAccount) {
		t.Fatalf("check found another account's user: %v", err)
	}
	// The same user on another platform is a different account.
	other, _, err := s.SaveAccount(ctx, NewAccount{Platform: "kugou", Cookie: "token=t; userid=1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateAccount(ctx, other.ID, AccountPatch{Check: check}); err != nil {
		t.Fatal(err)
	}
}

func TestMigrationMergesDuplicateAccounts(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "meting.db")
	key := make([]byte, 32)
	s, err := Open(ctx, path, key)
	if err != nil {
		t.Fatal(err)
	}
	save := func(cookie, user string) string {
		a, _, err := s.SaveAccount(ctx, NewAccount{Platform: "netease", Cookie: cookie, Profile: &Profile{UserID: user, Membership: music.VIP}})
		if err != nil {
			t.Fatal(err)
		}
		return a.ID
	}
	keep, shared := save("MUSIC_U=admin", "1"), save("MUSIC_U=shared", "2")
	expiredAdmin, working := save("MUSIC_U=expired", "3"), save("MUSIC_U=working", "4")
	// Recreate the schema of version 1, which allowed duplicates.
	for _, statement := range []string{
		"DROP INDEX accounts_upstream_user",
		"CREATE INDEX accounts_upstream_user ON accounts (platform, upstream_user_id) WHERE upstream_user_id <> ''",
		"UPDATE accounts SET upstream_user_id = '1', source = 'contribution', updated_at = updated_at + 1000, fm_priority = 1 WHERE id = '" + shared + "'",
		// An expired operator login next to a working contribution: the working cookie must survive.
		"UPDATE accounts SET valid = 0 WHERE id = '" + expiredAdmin + "'",
		"UPDATE accounts SET upstream_user_id = '3', source = 'contribution' WHERE id = '" + working + "'",
		"PRAGMA user_version = 1",
	} {
		if _, err := s.db.ExecContext(ctx, statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	_ = s.Close()

	s, err = Open(ctx, path, key)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	accounts, err := s.Accounts(ctx)
	if err != nil || len(accounts) != 2 {
		t.Fatalf("after migration: %+v %v", accounts, err)
	}
	byID := map[string]Account{}
	for _, a := range accounts {
		byID[a.ID] = a
	}
	if a, ok := byID[keep]; !ok || !a.FMPriority {
		t.Fatalf("operator account not kept with FM priority: %+v", accounts)
	}
	if _, ok := byID[working]; !ok {
		t.Fatalf("working contribution lost to an expired login: %+v", accounts)
	}
	if snapshots, _ := filepath.Glob(path + ".v1-*.bak"); len(snapshots) != 1 {
		t.Fatalf("snapshot before migration: %v", snapshots)
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE accounts SET upstream_user_id = '1'"); err == nil || !isUnique(err) {
		t.Fatalf("index does not enforce one account per upstream user: %v", err)
	}
}

func TestConcurrentSettingsUpdatesKeepTheCacheCurrent(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			if _, err := s.UpdateSettings(ctx, func(v *Settings) error { v.MonitorInterval = 5 + i; return nil }); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	stored, err := scanSettings(s.db.QueryRowContext(ctx, "SELECT "+settingsColumns+" FROM settings WHERE id = 1"), s.key)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Settings().MonitorInterval; got != stored.MonitorInterval {
		t.Fatalf("cache holds %d, database %d", got, stored.MonitorInterval)
	}
}

func TestRefreshedCookieSurvivesADuplicateCheck(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	profile := &Profile{UserID: "1", Membership: music.VIP}
	if _, _, err := s.SaveAccount(ctx, NewAccount{Platform: "tencent", Cookie: "uin=1; key=a", Profile: profile}); err != nil {
		t.Fatal(err)
	}
	// Saved without validation, so it has no upstream user yet.
	unchecked, _, err := s.SaveAccount(ctx, NewAccount{Platform: "tencent", Cookie: "uin=1; key=b"})
	if err != nil {
		t.Fatal(err)
	}
	check := &CheckResult{Profile: profile}
	if _, err := s.UpdateAccount(ctx, unchecked.ID, AccountPatch{Check: check}); !errors.Is(err, ErrDuplicateAccount) {
		t.Fatalf("strict check: %v", err)
	}
	if _, err := s.UpdateAccount(ctx, unchecked.ID, AccountPatch{Check: check, TolerateDuplicate: true}); err != nil {
		t.Fatalf("tolerant check: %v", err)
	}
	renewed := "uin=1; key=c"
	if _, err := s.UpdateAccount(ctx, unchecked.ID, AccountPatch{Cookie: &renewed, Check: check}); !errors.Is(err, ErrDuplicateAccount) {
		t.Fatalf("strict cookie update: %v", err)
	}
	if _, cookie, err := s.Credential(ctx, unchecked.ID); err != nil || cookie != "uin=1; key=b" {
		t.Fatalf("rejected update changed credential: %q %v", cookie, err)
	}
	account, err := s.UpdateAccount(ctx, unchecked.ID, AccountPatch{Cookie: &renewed, Check: check, TolerateDuplicate: true})
	if err != nil {
		t.Fatalf("renewal lost: %v", err)
	}
	if _, cookie, err := s.Credential(ctx, unchecked.ID); err != nil || cookie != renewed {
		t.Fatalf("credential %q %v", cookie, err)
	}
	if account.UpstreamUserID != "" || account.Valid == nil || !*account.Valid {
		t.Fatalf("duplicate should be valid without claiming the upstream user: %+v", account)
	}
}
