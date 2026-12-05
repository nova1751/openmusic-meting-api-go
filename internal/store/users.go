package store

import (
	"context"
	"database/sql"
	"errors"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

type User struct {
	ID           int64
	Username     string
	Role         string
	PasswordHash string
	// TOTPSecret is empty when two-factor authentication is off.
	TOTPSecret  string
	TOTPStep    int64
	CreatedBy   string
	CreatedAt   int64
	LastLoginAt *int64
}

const (
	userColumns   = `id, username, role, password_hash, COALESCE(totp_secret, ''), totp_step, created_by, created_at, last_login_at`
	totpSecretAAD = "store:totp_secret:v1"
)

type scanner interface{ Scan(...any) error }

func scanUser(row scanner, key []byte) (User, error) {
	var u User
	var lastLogin sql.NullInt64
	err := row.Scan(&u.ID, &u.Username, &u.Role, &u.PasswordHash, &u.TOTPSecret, &u.TOTPStep, &u.CreatedBy, &u.CreatedAt, &lastLogin)
	if errors.Is(err, sql.ErrNoRows) {
		return u, ErrNotFound
	}
	if err != nil {
		return u, err
	}
	if u.TOTPSecret != "" {
		u.TOTPSecret, err = OpenSecret(key, totpSecretAAD, u.TOTPSecret)
		if err != nil {
			return u, err
		}
	}
	u.LastLoginAt = nullInt(lastLogin)
	return u, nil
}

func (s *Store) User(ctx context.Context, username string) (User, error) {
	return scanUser(s.db.QueryRowContext(ctx, "SELECT "+userColumns+" FROM users WHERE username = ?", username), s.key)
}

func (s *Store) Users(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+userColumns+" FROM users ORDER BY username")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	users := []User{}
	for rows.Next() {
		u, err := scanUser(rows, s.key)
		if err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

func (s *Store) HasUsers(ctx context.Context) (bool, error) {
	var found bool
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM users)").Scan(&found)
	return found, err
}

func (s *Store) CreateUser(ctx context.Context, u User) (User, error) {
	if u.CreatedAt == 0 {
		u.CreatedAt = s.millis()
	}
	err := s.tx(ctx, func(tx *sql.Tx) error { return insertUser(ctx, tx, s.key, &u) })
	return u, err
}

func sealOptional(key []byte, aad, value string) (string, error) {
	if value == "" {
		return "", nil
	}
	return SealSecret(key, aad, value)
}

func insertUser(ctx context.Context, tx *sql.Tx, key []byte, u *User) error {
	sealedTOTP, err := sealOptional(key, totpSecretAAD, u.TOTPSecret)
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO users (username, role, password_hash, totp_secret, totp_step, created_by, created_at, last_login_at)
		VALUES (?, ?, ?, NULLIF(?, ''), ?, ?, ?, ?)`, u.Username, u.Role, u.PasswordHash, sealedTOTP, u.TOTPStep, u.CreatedBy, u.CreatedAt, u.LastLoginAt)
	if isUnique(err) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	u.ID, err = result.LastInsertId()
	return err
}

// UpdateUser applies change to the user inside a transaction. Renames that
// collide return ErrConflict; demoting the last administrator returns ErrLastAdmin.
func (s *Store) UpdateUser(ctx context.Context, username string, change func(*User) error) (User, error) {
	var u User
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var err error
		u, err = scanUser(tx.QueryRowContext(ctx, "SELECT "+userColumns+" FROM users WHERE username = ?", username), s.key)
		if err != nil {
			return err
		}
		if err := change(&u); err != nil {
			return err
		}
		sealedTOTP, err := sealOptional(s.key, totpSecretAAD, u.TOTPSecret)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE users SET username = ?, role = ?, password_hash = ?, totp_secret = NULLIF(?, ''), totp_step = ?
			WHERE id = ?`, u.Username, u.Role, u.PasswordHash, sealedTOTP, u.TOTPStep, u.ID)
		if isUnique(err) {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		return requireAdmin(ctx, tx)
	})
	return u, err
}

func (s *Store) DeleteUser(ctx context.Context, username string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, "DELETE FROM users WHERE username = ?", username)
		if err != nil {
			return err
		}
		if n, _ := result.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return requireAdmin(ctx, tx)
	})
}

func requireAdmin(ctx context.Context, tx *sql.Tx) error {
	var found bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM users WHERE role = 'admin')").Scan(&found); err != nil {
		return err
	}
	if !found {
		return ErrLastAdmin
	}
	return nil
}

func (s *Store) RecordLogin(ctx context.Context, username string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE users SET last_login_at = ? WHERE username = ?", s.millis(), username)
	return err
}

// UseTOTPStep records the time step of an accepted TOTP code. A step that is
// not newer than the last accepted one is a replayed code: ErrStale.
func (s *Store) UseTOTPStep(ctx context.Context, username string, step int64) error {
	result, err := s.db.ExecContext(ctx, "UPDATE users SET totp_step = ? WHERE username = ? AND totp_step < ?", step, username, step)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return ErrStale
	}
	return nil
}

func isUnique(err error) bool {
	var sqliteErr *sqlite.Error
	return errors.As(err, &sqliteErr) &&
		(sqliteErr.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE || sqliteErr.Code() == sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY)
}
