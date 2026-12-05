package store

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strconv"
	"time"
)

// Snapshot is a complete data set to load into an empty database, such as the
// contents of a Node data directory.
type Snapshot struct {
	Source        string
	Users         []User
	Accounts      []ImportedAccount
	Tokens        []ImportedToken
	Settings      Settings
	MonitorEvents []MonitorEvent
}

type ImportedAccount struct {
	Account
	Cookie          string
	RevokeTokenHash []byte
}

type ImportedToken struct {
	Token
	Hash []byte
}

var adminPathPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{3,128}$`)

// ValidAdminPath reports whether name can serve the admin page without
// shadowing an API route.
func ValidAdminPath(name string) bool {
	switch name {
	case "api", "test", "audio", "livez", "readyz":
		return false
	default:
		return adminPathPattern.MatchString(name)
	}
}

// DefaultSettings are the values of a new database.
func DefaultSettings() Settings {
	return Settings{AdminPath: "admin", OpenMusicAuth: true, BackupEnabled: true, MonitorInterval: 60,
		WebhookContentType: "application/json", WebhookHeaders: map[string]string{}}
}

// Import loads snap into an empty database in one transaction.
func (s *Store) Import(ctx context.Context, snap Snapshot) error {
	empty, err := s.Empty(ctx)
	if err != nil {
		return err
	}
	if !empty {
		return errors.New("store: import requires an empty database")
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		for i := range snap.Users {
			if err := insertUser(ctx, tx, s.key, &snap.Users[i]); err != nil {
				return err
			}
		}
		for _, a := range snap.Accounts {
			sealed, err := SealCredential(s.key, a.ID, a.Platform, a.Cookie)
			if err != nil {
				return err
			}
			var valid any
			if a.Valid != nil {
				valid = boolInt(*a.Valid)
			}
			var contributionKey any
			if a.ContributionKey != "" {
				contributionKey = a.ContributionKey
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO accounts (id, platform, credential, note, active, valid, validation_error,
				validated_at, upstream_user_id, nickname, membership, source, contribution_key, contributor, revoke_token_hash,
				fm_priority, created_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				a.ID, a.Platform, sealed, a.Note, boolInt(a.Active), valid, a.ValidationError, a.ValidatedAt, a.UpstreamUserID,
				a.Nickname, string(a.Membership), a.Source, contributionKey, a.Contributor, a.RevokeTokenHash,
				boolInt(a.FMPriority), a.CreatedBy, a.CreatedAt, a.UpdatedAt)
			if err != nil {
				return err
			}
		}
		for _, t := range snap.Tokens {
			if _, err := tx.ExecContext(ctx, `INSERT INTO api_tokens (id, name, token_hash, created_by, created_at, last_used_at, usage_count)
				VALUES (?, ?, ?, ?, ?, ?, ?)`, t.ID, t.Name, t.Hash, t.CreatedBy, t.CreatedAt, t.LastUsedAt, t.UsageCount); err != nil {
				return err
			}
		}
		if err := writeSettings(ctx, tx, s.key, snap.Settings); err != nil {
			return err
		}
		for _, e := range snap.MonitorEvents {
			var success any
			if e.Success != nil {
				success = boolInt(*e.Success)
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO monitor_events (at, type, account_id, platform, note, success, total_checked, errors)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, e.At, e.Type, e.AccountID, e.Platform, e.Note, success, e.TotalChecked, e.Errors); err != nil {
				return err
			}
		}
		if err := setMeta(ctx, tx, "imported_from", snap.Source); err != nil {
			return err
		}
		return setMeta(ctx, tx, "imported_at", strconv.FormatInt(time.Now().UnixMilli(), 10))
	})
	if err != nil {
		return err
	}
	s.accountsVersion.Add(1)
	s.tokensVersion.Add(1)
	return s.reloadSettings(ctx)
}
