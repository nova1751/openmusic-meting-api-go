package store

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/nova1751/openmusic-meting-api-go/internal/music"
)

// ErrNotEligible reports an FM priority request for an inactive or invalid account.
var ErrNotEligible = errors.New("account is inactive or invalid")

type Account struct {
	ID              string
	Platform        string
	Note            string
	Active          bool
	Valid           *bool
	ValidationError string
	ValidatedAt     *int64
	UpstreamUserID  string
	Nickname        string
	Membership      music.Membership
	Source          string
	ContributionKey string
	Contributor     string
	FMPriority      bool
	CreatedBy       string
	CreatedAt       int64
	UpdatedAt       int64
}

// Profile is what an upstream account check reports.
type Profile struct {
	UserID     string
	Nickname   string
	Membership music.Membership
}

type Contribution struct {
	Key             string
	Contributor     string
	RevokeTokenHash []byte
}

type NewAccount struct {
	Platform  string
	Cookie    string
	Note      string
	CreatedBy string
	// Profile is nil when the cookie was saved without an upstream check.
	Profile      *Profile
	Contribution *Contribution
}

// CheckResult records the outcome of an upstream check.
type CheckResult struct {
	Profile *Profile
	// Error is set, and Profile nil, when upstream rejected the credential.
	Error string
}

// AccountPatch changes only the fields that are set.
type AccountPatch struct {
	Note       *string
	Active     *bool
	FMPriority *bool
	// Cookie replaces the credential; unless Check is set, the account then
	// counts as unchecked.
	Cookie *string
	Check  *CheckResult
	// IfCookie makes the update conditional on the current credential.
	IfCookie *string
}

const accountColumns = `id, platform, credential, note, active, valid, validation_error, validated_at, upstream_user_id,
	nickname, membership, source, COALESCE(contribution_key, ''), contributor, fm_priority, created_by, created_at, updated_at`

func scanAccount(row scanner) (Account, string, error) {
	var a Account
	var credential string
	var valid, validatedAt sql.NullInt64
	err := row.Scan(&a.ID, &a.Platform, &credential, &a.Note, &a.Active, &valid, &a.ValidationError, &validatedAt,
		&a.UpstreamUserID, &a.Nickname, &a.Membership, &a.Source, &a.ContributionKey, &a.Contributor, &a.FMPriority,
		&a.CreatedBy, &a.CreatedAt, &a.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return a, "", ErrNotFound
	}
	if valid.Valid {
		v := valid.Int64 == 1
		a.Valid = &v
	}
	a.ValidatedAt = nullInt(validatedAt)
	return a, credential, err
}

// AccountsVersion changes whenever account data changes.
func (s *Store) AccountsVersion() uint64 { return s.accountsVersion.Load() }

func (s *Store) Accounts(ctx context.Context) ([]Account, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+accountColumns+" FROM accounts ORDER BY platform, created_at, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	accounts := []Account{}
	for rows.Next() {
		a, _, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		accounts = append(accounts, a)
	}
	return accounts, rows.Err()
}

func (s *Store) Account(ctx context.Context, id string) (Account, error) {
	a, _, err := scanAccount(s.db.QueryRowContext(ctx, "SELECT "+accountColumns+" FROM accounts WHERE id = ?", id))
	return a, err
}

// Credential returns the account and its decrypted cookie.
func (s *Store) Credential(ctx context.Context, id string) (Account, string, error) {
	a, sealed, err := scanAccount(s.db.QueryRowContext(ctx, "SELECT "+accountColumns+" FROM accounts WHERE id = ?", id))
	if err != nil {
		return a, "", err
	}
	cookie, err := OpenCredential(s.key, a.ID, a.Platform, sealed)
	return a, cookie, err
}

// SaveAccount stores a new login. A login for an upstream user (or a
// contribution) that is already stored replaces that account's credential
// instead of adding a duplicate; created reports which happened.
func (s *Store) SaveAccount(ctx context.Context, in NewAccount) (account Account, created bool, err error) {
	if !music.KnownPlatform(in.Platform) || in.Cookie == "" {
		return Account{}, false, errors.New("invalid account")
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		id, err := matchAccount(ctx, tx, in)
		if err != nil {
			return err
		}
		now := s.millis()
		created = id == ""
		if created {
			if id, err = newAccountID(); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO accounts (id, platform, credential, note, created_by, created_at, updated_at)
				VALUES (?, ?, '', ?, ?, ?, ?)`, id, in.Platform, in.Note, in.CreatedBy, now, now); err != nil {
				return err
			}
		} else if in.Note != "" {
			if _, err := tx.ExecContext(ctx, "UPDATE accounts SET note = ? WHERE id = ? AND note = ''", in.Note, id); err != nil {
				return err
			}
		}
		if err := setCredential(ctx, tx, s.key, id, in.Platform, in.Cookie, now); err != nil {
			return err
		}
		if in.Profile != nil {
			if err := setCheck(ctx, tx, id, CheckResult{Profile: in.Profile}, now); err != nil {
				return err
			}
		}
		if c := in.Contribution; c != nil {
			if _, err := tx.ExecContext(ctx, `UPDATE accounts SET source = 'contribution', contribution_key = ?, contributor = ?,
				revoke_token_hash = ? WHERE id = ?`, c.Key, c.Contributor, c.RevokeTokenHash, id); err != nil {
				if isUnique(err) {
					return ErrConflict
				}
				return err
			}
		}
		account, _, err = scanAccount(tx.QueryRowContext(ctx, "SELECT "+accountColumns+" FROM accounts WHERE id = ?", id))
		return err
	})
	if err == nil {
		s.accountsVersion.Add(1)
	}
	return account, created, err
}

func matchAccount(ctx context.Context, tx *sql.Tx, in NewAccount) (string, error) {
	var query string
	var args []any
	switch {
	case in.Contribution != nil:
		query, args = "SELECT id FROM accounts WHERE contribution_key = ?", []any{in.Contribution.Key}
	case in.Profile != nil && in.Profile.UserID != "":
		query, args = "SELECT id FROM accounts WHERE platform = ? AND upstream_user_id = ?", []any{in.Platform, in.Profile.UserID}
	default:
		return "", nil
	}
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return "", err
		}
		ids = append(ids, id)
	}
	if len(ids) > 1 {
		return "", errors.New("several stored accounts belong to this upstream user")
	}
	if len(ids) == 1 {
		return ids[0], rows.Err()
	}
	return "", rows.Err()
}

func newAccountID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func setCredential(ctx context.Context, tx *sql.Tx, key []byte, id, platform, cookie string, now int64) error {
	if strings.ContainsAny(cookie, "\r\n") {
		return errors.New("invalid account cookie")
	}
	sealed, err := SealCredential(key, id, platform, cookie)
	if err != nil {
		return err
	}
	// A new login says nothing about the previous login's membership.
	_, err = tx.ExecContext(ctx, `UPDATE accounts SET credential = ?, valid = NULL, validation_error = '', validated_at = NULL,
		membership = 'free', updated_at = ? WHERE id = ?`, sealed, now, id)
	return err
}

func setCheck(ctx context.Context, tx *sql.Tx, id string, check CheckResult, now int64) error {
	if p := check.Profile; p != nil {
		_, err := tx.ExecContext(ctx, `UPDATE accounts SET valid = 1, validation_error = '', validated_at = ?, upstream_user_id = ?,
			nickname = ?, membership = ?, updated_at = ? WHERE id = ?`, now, p.UserID, p.Nickname, string(p.Membership), now, id)
		return err
	}
	// Keep the nickname so the operator can still tell which login expired.
	_, err := tx.ExecContext(ctx, `UPDATE accounts SET valid = 0, validation_error = ?, validated_at = ?, fm_priority = 0,
		updated_at = ? WHERE id = ?`, check.Error, now, now, id)
	return err
}

func (s *Store) UpdateAccount(ctx context.Context, id string, patch AccountPatch) (Account, error) {
	var account Account
	err := s.tx(ctx, func(tx *sql.Tx) error {
		current, sealed, err := scanAccount(tx.QueryRowContext(ctx, "SELECT "+accountColumns+" FROM accounts WHERE id = ?", id))
		if err != nil {
			return err
		}
		if patch.IfCookie != nil {
			cookie, err := OpenCredential(s.key, id, current.Platform, sealed)
			if err != nil {
				return err
			}
			if cookie != *patch.IfCookie {
				return ErrStale
			}
		}
		now := s.millis()
		if patch.Note != nil {
			if _, err := tx.ExecContext(ctx, "UPDATE accounts SET note = ?, updated_at = ? WHERE id = ?", *patch.Note, now, id); err != nil {
				return err
			}
		}
		if patch.Active != nil {
			if _, err := tx.ExecContext(ctx, `UPDATE accounts SET active = ?, fm_priority = fm_priority AND ?, updated_at = ? WHERE id = ?`,
				boolInt(*patch.Active), boolInt(*patch.Active), now, id); err != nil {
				return err
			}
		}
		if patch.Cookie != nil {
			if err := setCredential(ctx, tx, s.key, id, current.Platform, *patch.Cookie, now); err != nil {
				return err
			}
		}
		if patch.Check != nil {
			if err := setCheck(ctx, tx, id, *patch.Check, now); err != nil {
				return err
			}
		}
		if patch.FMPriority != nil {
			if err := setFMPriority(ctx, tx, id, current.Platform, *patch.FMPriority); err != nil {
				return err
			}
		}
		account, _, err = scanAccount(tx.QueryRowContext(ctx, "SELECT "+accountColumns+" FROM accounts WHERE id = ?", id))
		return err
	})
	if err == nil {
		s.accountsVersion.Add(1)
	}
	return account, err
}

func setFMPriority(ctx context.Context, tx *sql.Tx, id, platform string, enabled bool) error {
	if !enabled {
		_, err := tx.ExecContext(ctx, "UPDATE accounts SET fm_priority = 0 WHERE id = ?", id)
		return err
	}
	var eligible bool
	if err := tx.QueryRowContext(ctx, "SELECT active = 1 AND valid IS NOT 0 FROM accounts WHERE id = ?", id).Scan(&eligible); err != nil {
		return err
	}
	if !eligible {
		return ErrNotEligible
	}
	if _, err := tx.ExecContext(ctx, "UPDATE accounts SET fm_priority = 0 WHERE platform = ? AND id <> ?", platform, id); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "UPDATE accounts SET fm_priority = 1 WHERE id = ?", id)
	return err
}

func (s *Store) DeleteAccount(ctx context.Context, id string) error {
	result, err := s.db.ExecContext(ctx, "DELETE FROM accounts WHERE id = ?", id)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	s.accountsVersion.Add(1)
	return nil
}

// RevokeContribution deletes the shared account whose revocation token hashes to hash.
func (s *Store) RevokeContribution(ctx context.Context, hash []byte) error {
	result, err := s.db.ExecContext(ctx, "DELETE FROM accounts WHERE source = 'contribution' AND revoke_token_hash = ?", hash)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	s.accountsVersion.Add(1)
	return nil
}

// Contributions lists shared accounts that have not been found invalid, newest first.
func (s *Store) Contributions(ctx context.Context, limit int) ([]Account, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+accountColumns+` FROM accounts
		WHERE source = 'contribution' AND valid IS NOT 0 ORDER BY updated_at DESC, id LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	accounts := []Account{}
	for rows.Next() {
		a, _, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		accounts = append(accounts, a)
	}
	return accounts, rows.Err()
}

// PlaybackAccounts returns decrypted credentials of active accounts that have
// not been found invalid, grouped by platform in the order they should be
// tried: SVIP first, then operator-added accounts, then contributions, newest
// first within each group.
func (s *Store) PlaybackAccounts(ctx context.Context) (map[string][]music.Account, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+accountColumns+" FROM accounts WHERE active = 1 AND valid IS NOT 0")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type candidate struct {
		Account
		cookie string
	}
	var candidates []candidate
	for rows.Next() {
		a, sealed, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		cookie, err := OpenCredential(s.key, a.ID, a.Platform, sealed)
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, candidate{a, strings.TrimSpace(cookie)})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rank := func(a Account) int {
		switch {
		case a.Membership == music.SVIP:
			return 3
		case a.Source == "admin":
			return 2
		default:
			return 1
		}
	}
	slices.SortStableFunc(candidates, func(a, b candidate) int {
		return cmp.Or(cmp.Compare(rank(b.Account), rank(a.Account)), cmp.Compare(b.UpdatedAt, a.UpdatedAt), cmp.Compare(a.ID, b.ID))
	})
	result := map[string][]music.Account{}
	seen := map[string]bool{}
	for _, c := range candidates {
		key := c.Platform + "\x00" + c.cookie
		if c.cookie == "" || seen[key] {
			continue
		}
		seen[key] = true
		result[c.Platform] = append(result[c.Platform], music.Account{Cookie: c.cookie, Membership: c.Membership, FMPriority: c.FMPriority})
	}
	return result, nil
}

// playbackCache keeps decrypted playback credentials until accounts change.
type playbackCache struct {
	mu       sync.Mutex
	version  uint64
	loaded   bool
	accounts map[string][]music.Account
}

// CachedPlaybackAccounts is PlaybackAccounts without a query per request.
func (s *Store) CachedPlaybackAccounts(ctx context.Context) (map[string][]music.Account, error) {
	s.playback.mu.Lock()
	defer s.playback.mu.Unlock()
	version := s.accountsVersion.Load()
	if s.playback.loaded && s.playback.version == version {
		return s.playback.accounts, nil
	}
	accounts, err := s.PlaybackAccounts(ctx)
	if err != nil {
		return nil, err
	}
	s.playback.accounts, s.playback.version, s.playback.loaded = accounts, version, true
	return accounts, nil
}
