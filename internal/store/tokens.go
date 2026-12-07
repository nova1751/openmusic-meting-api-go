package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"sync"
	"sync/atomic"
)

type Token struct {
	ID         string
	Name       string
	CreatedBy  string
	CreatedAt  int64
	LastUsedAt *int64
	UsageCount int64
}

// TokenPrefix marks generated API tokens so they are recognisable in logs and secret scanners.
const TokenPrefix = "mapi_"

const tokenColumns = "id, name, created_by, created_at, last_used_at, usage_count"

func scanToken(row scanner) (Token, error) {
	var t Token
	var lastUsed sql.NullInt64
	err := row.Scan(&t.ID, &t.Name, &t.CreatedBy, &t.CreatedAt, &lastUsed, &t.UsageCount)
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrNotFound
	}
	t.LastUsedAt = nullInt(lastUsed)
	return t, err
}

// HashToken is the stored form of a bearer token. Tokens are high-entropy
// random strings, so an unsalted SHA-256 is enough.
func HashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func (s *Store) Tokens(ctx context.Context) ([]Token, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+tokenColumns+" FROM api_tokens ORDER BY created_at DESC, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tokens := []Token{}
	for rows.Next() {
		t, err := scanToken(rows)
		if err != nil {
			return nil, err
		}
		tokens = append(tokens, t)
	}
	return tokens, rows.Err()
}

// CreateToken generates a token and returns its only plaintext copy.
func (s *Store) CreateToken(ctx context.Context, name, createdBy string) (Token, string, error) {
	random := make([]byte, 44)
	if _, err := rand.Read(random); err != nil {
		return Token{}, "", err
	}
	id := base64.RawURLEncoding.EncodeToString(random[:12])
	secret := TokenPrefix + base64.RawURLEncoding.EncodeToString(random[12:])
	t := Token{ID: id, Name: name, CreatedBy: createdBy, CreatedAt: s.millis()}
	_, err := s.db.ExecContext(ctx, "INSERT INTO api_tokens (id, name, token_hash, created_by, created_at) VALUES (?, ?, ?, ?, ?)",
		t.ID, t.Name, HashToken(secret), t.CreatedBy, t.CreatedAt)
	if err == nil {
		s.tokensVersion.Add(1)
	}
	return t, secret, err
}

func (s *Store) RenameToken(ctx context.Context, id, name string) (Token, error) {
	return scanToken(s.db.QueryRowContext(ctx, "UPDATE api_tokens SET name = ? WHERE id = ? RETURNING "+tokenColumns, name, id))
}

func (s *Store) DeleteToken(ctx context.Context, id string) error {
	result, err := s.db.ExecContext(ctx, "DELETE FROM api_tokens WHERE id = ?", id)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	s.tokensVersion.Add(1)
	return nil
}

type tokenSnapshot struct {
	version uint64
	byHash  map[[sha256.Size]byte]string
}

// tokenCache keeps an immutable SHA-256 token map behind an atomic pointer for lock-free reads.
type tokenCache struct {
	snap atomic.Pointer[tokenSnapshot]
	mu   sync.Mutex
}

// TokenID returns the id of the stored token, or ErrNotFound.
func (s *Store) TokenID(ctx context.Context, token string) (string, error) {
	digest := sha256.Sum256([]byte(token))

	version := s.tokensVersion.Load()
	if snap := s.tokens.snap.Load(); snap != nil && snap.version == version {
		id, ok := snap.byHash[digest]
		if !ok {
			return "", ErrNotFound
		}
		return id, nil
	}

	s.tokens.mu.Lock()
	defer s.tokens.mu.Unlock()
	version = s.tokensVersion.Load()
	if snap := s.tokens.snap.Load(); snap != nil && snap.version == version {
		id, ok := snap.byHash[digest]
		if !ok {
			return "", ErrNotFound
		}
		return id, nil
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id, token_hash FROM api_tokens")
	if err != nil {
		return "", err
	}
	defer rows.Close()
	byHash := make(map[[sha256.Size]byte]string)
	for rows.Next() {
		var id string
		var hash []byte
		if err := rows.Scan(&id, &hash); err != nil {
			return "", err
		}
		if len(hash) == sha256.Size {
			byHash[[sha256.Size]byte(hash)] = id
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	s.tokens.snap.Store(&tokenSnapshot{version: version, byHash: byHash})
	id, ok := byHash[digest]
	if !ok {
		return "", ErrNotFound
	}
	return id, nil
}

func (s *Store) HasTokens(ctx context.Context) (bool, error) {
	var found bool
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM api_tokens)").Scan(&found)
	return found, err
}

// tokenUsage batches usage statistics so API requests never wait for a write.
type tokenUsage struct {
	mu      sync.Mutex
	pending map[string]usage
}

type usage struct {
	count int64
	last  int64
}

// RecordTokenUse counts one authenticated request; FlushTokenUsage persists the counts.
func (s *Store) RecordTokenUse(id string) {
	s.usage.mu.Lock()
	defer s.usage.mu.Unlock()
	if s.usage.pending == nil {
		s.usage.pending = make(map[string]usage)
	}
	u := s.usage.pending[id]
	u.count++
	u.last = s.millis()
	s.usage.pending[id] = u
}

func (s *Store) FlushTokenUsage(ctx context.Context) error {
	s.usage.mu.Lock()
	batch := s.usage.pending
	s.usage.pending = nil
	s.usage.mu.Unlock()
	if len(batch) == 0 {
		return nil
	}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		for id, u := range batch {
			if _, err := tx.ExecContext(ctx, `UPDATE api_tokens SET usage_count = usage_count + ?,
				last_used_at = MAX(COALESCE(last_used_at, 0), ?) WHERE id = ?`, u.count, u.last, id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		// Put the counts back so the next flush retries them.
		s.usage.mu.Lock()
		if s.usage.pending == nil {
			s.usage.pending = make(map[string]usage, len(batch))
		}
		for id, u := range batch {
			current := s.usage.pending[id]
			s.usage.pending[id] = usage{count: current.count + u.count, last: max(current.last, u.last)}
		}
		s.usage.mu.Unlock()
	}
	return err
}
