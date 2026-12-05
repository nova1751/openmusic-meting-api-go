// Package store keeps users, music accounts, API tokens, settings and
// monitoring history in one SQLite database. One process owns the database;
// it is opened in WAL mode so reads never wait for a writer.
package store

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite"
)

var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("already exists")
	// ErrLastAdmin protects the invariant that an administrator always exists.
	ErrLastAdmin = errors.New("at least one administrator is required")
	// ErrStale reports that a conditional update lost a race.
	ErrStale = errors.New("record changed concurrently")
	// ErrKeyMismatch reports a credential key other than the one the database was sealed with.
	ErrKeyMismatch = errors.New("store: the credential key does not match this database; restore the original " +
		"METING_COOKIE_ENCRYPTION_KEY, METING_COOKIE_KEY_FILE or <data dir>/cookie-encryption.key")
)

//go:embed migrations/*.sql
var migrations embed.FS

type Store struct {
	db   *sql.DB
	path string
	key  []byte
	now  func() time.Time

	settings atomic.Pointer[Settings]
	// settingsMu orders settings writes so the cache always holds the last commit.
	settingsMu sync.Mutex
	// accountsVersion changes after every committed account write so callers
	// can cache decrypted credentials.
	accountsVersion atomic.Uint64
	tokensVersion   atomic.Uint64
	usage           tokenUsage
	playback        playbackCache
	tokens          tokenCache
	log             atomic.Pointer[slog.Logger]
}

// SetLogger sets where the store reports recoverable problems; the default is slog.Default().
func (s *Store) SetLogger(logger *slog.Logger) { s.log.Store(logger) }

func (s *Store) logger() *slog.Logger {
	if logger := s.log.Load(); logger != nil {
		return logger
	}
	return slog.Default()
}

// Open creates the database file with owner-only permissions if necessary,
// applies pending migrations and loads the settings cache. key is the 32-byte
// AES key that seals music credentials.
func Open(ctx context.Context, path string, key []byte) (*Store, error) {
	if len(key) != 32 {
		return nil, errors.New("store: credential key must be 32 bytes")
	}
	if strings.ContainsAny(path, "?#") {
		return nil, errors.New("store: database path must not contain ? or #")
	}
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("store: create database: %w", err)
	}
	_ = file.Close()
	query := url.Values{}
	for _, pragma := range []string{
		"busy_timeout(5000)",
		"journal_mode(WAL)",
		"synchronous(NORMAL)",
		"foreign_keys(ON)",
		"temp_store(MEMORY)",
		"cache_size(-2000)",
		"mmap_size(0)",
		"journal_size_limit(16777216)",
	} {
		query.Add("_pragma", pragma)
	}
	// Write transactions take the lock up front instead of failing on upgrade.
	query.Set("_txlock", "immediate")
	db, err := sql.Open("sqlite", path+"?"+query.Encode())
	if err != nil {
		return nil, fmt.Errorf("store: open database: %w", err)
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)
	db.SetConnMaxIdleTime(5 * time.Minute)
	s := &Store{db: db, path: path, key: key, now: time.Now}
	if err := s.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := s.verifyKey(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := s.reloadSettings(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, _ = s.db.ExecContext(ctx, "PRAGMA optimize")
	_, _ = s.db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)")
	return s.db.Close()
}

const keyCheckMeta = "credential_key_check"

func keyCheck(key []byte) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("openmusic-meting credential key check v1"))
	return hex.EncodeToString(mac.Sum(nil))
}

// verifyKey refuses a key other than the one the database was first opened
// with, so a lost or replaced key stops startup instead of silently making
// every stored credential undecryptable.
func (s *Store) verifyKey(ctx context.Context) error {
	want := keyCheck(s.key)
	stored, err := s.Meta(ctx, keyCheckMeta)
	if err == nil {
		if !hmac.Equal([]byte(stored), []byte(want)) {
			return ErrKeyMismatch
		}
		return nil
	}
	if !errors.Is(err, ErrNotFound) {
		return fmt.Errorf("store: read key check: %w", err)
	}
	// A database written before the check existed proves the key on a stored credential.
	var id, platform, credential string
	err = s.db.QueryRowContext(ctx, "SELECT id, platform, credential FROM accounts WHERE credential LIKE ? LIMIT 1",
		sealedPrefix+"%").Scan(&id, &platform, &credential)
	switch {
	case err == nil:
		if _, err := OpenCredential(s.key, id, platform, credential); err != nil {
			return ErrKeyMismatch
		}
	case !errors.Is(err, sql.ErrNoRows):
		return fmt.Errorf("store: check credential key: %w", err)
	}
	return s.tx(ctx, func(tx *sql.Tx) error { return setMeta(ctx, tx, keyCheckMeta, want) })
}

// Ping reports whether the database answers queries; used by readiness checks.
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

func (s *Store) millis() int64 { return s.now().UnixMilli() }

// migrate applies embedded migrations in file-name order. PRAGMA user_version
// records how many have run; each migration commits atomically with it.
func (s *Store) migrate(ctx context.Context) error {
	entries, err := fs.ReadDir(migrations, "migrations")
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	slices.Sort(names)
	var version int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("store: read schema version: %w", err)
	}
	if version > len(names) {
		return fmt.Errorf("store: database schema %d is newer than this build supports (%d)", version, len(names))
	}
	if version > 0 && version < len(names) {
		// Migrations may rewrite data, so an upgrade can always be rolled back.
		snapshot := fmt.Sprintf("%s.v%d-%s.bak", s.path, version, s.now().UTC().Format("20060102T150405Z"))
		if err := s.Backup(ctx, snapshot); err != nil {
			return fmt.Errorf("store: snapshot before upgrading schema %d: %w", version, err)
		}
		s.logger().Info("database snapshot taken before a schema upgrade", "path", snapshot, "from", version, "to", len(names))
	}
	for i := version; i < len(names); i++ {
		body, err := migrations.ReadFile("migrations/" + names[i])
		if err != nil {
			return err
		}
		err = s.tx(ctx, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, string(body)); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", i+1))
			return err
		})
		if err != nil {
			return fmt.Errorf("store: migration %s: %w", names[i], err)
		}
	}
	return nil
}

// tx runs fn in a write transaction and commits when it returns nil.
func (s *Store) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// Meta returns a value from the key-value metadata table.
func (s *Store) Meta(ctx context.Context, key string) (string, error) {
	var value string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM meta WHERE key = ?", key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return value, err
}

func setMeta(ctx context.Context, tx *sql.Tx, key, value string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value", key, value)
	return err
}

// Empty reports whether the database has no users, accounts or tokens yet.
func (s *Store) Empty(ctx context.Context) (bool, error) {
	var found bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM users) OR EXISTS (SELECT 1 FROM accounts) OR EXISTS (SELECT 1 FROM api_tokens)`).Scan(&found)
	return !found, err
}

// Backup writes a consistent copy of the database to path, which must not exist.
// The snapshot is created inside a private 0700 staging directory and chmodded
// to 0600 before atomic rename so it is never world-readable.
func (s *Store) Backup(ctx context.Context, path string) error {
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("store: backup target already exists: %s", path)
	}
	stageDir, err := os.MkdirTemp(filepath.Dir(path), ".meting-backup-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stageDir)
	if err := os.Chmod(stageDir, 0o700); err != nil {
		return err
	}
	stageFile := filepath.Join(stageDir, "snapshot.db")
	if _, err := s.db.ExecContext(ctx, "VACUUM INTO ?", stageFile); err != nil {
		return err
	}
	if err := os.Chmod(stageFile, 0o600); err != nil {
		return err
	}
	return os.Rename(stageFile, path)
}

// DefaultPath is the database location inside a data directory.
func DefaultPath(dataDir string) string { return filepath.Join(dataDir, "meting.db") }

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func nullInt(value sql.NullInt64) *int64 {
	if !value.Valid {
		return nil
	}
	return &value.Int64
}
