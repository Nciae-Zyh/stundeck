package store

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// MappingKey never contains the original bearer credential.
type MappingKey struct {
	CreatedAt time.Time `json:"createdAt"`
	ExpiresAt time.Time `json:"expiresAt"`
	Scope     string    `json:"-"`
	TokenHash []byte    `json:"-"`
}

func (k MappingKey) Active(scope string, now time.Time) bool {
	return k.Scope == scope && now.Before(k.ExpiresAt)
}

func (k MappingKey) Accepts(token, scope string, now time.Time) bool {
	hash := sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare(hash[:], k.TokenHash) == 1 && k.Active(scope, now)
}

func (s *Store) RotateMappingKey(ctx context.Context, serviceID, token, scope string, expiresAt time.Time) (MappingKey, error) {
	hash := sha256.Sum256([]byte(token))
	key := MappingKey{CreatedAt: time.Now().UTC(), ExpiresAt: expiresAt.UTC(), Scope: scope}
	_, err := s.db.ExecContext(ctx, `INSERT INTO service_mapping_keys
(service_id, token_hash, scope, created_at, expires_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT(service_id) DO UPDATE SET token_hash=excluded.token_hash, scope=excluded.scope,
created_at=excluded.created_at, expires_at=excluded.expires_at`,
		serviceID, hash[:], scope, timeText(key.CreatedAt), timeText(key.ExpiresAt))
	if err != nil {
		return MappingKey{}, fmt.Errorf("rotate mapping key: %w", err)
	}
	return key, nil
}

func (s *Store) MappingKey(ctx context.Context, serviceID string) (MappingKey, error) {
	var key MappingKey
	var created, expires string
	err := s.db.QueryRowContext(ctx, `SELECT token_hash, scope, created_at, expires_at
FROM service_mapping_keys WHERE service_id = ?`, serviceID).Scan(&key.TokenHash, &key.Scope, &created, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return MappingKey{}, ErrNotFound
	}
	if err != nil {
		return MappingKey{}, fmt.Errorf("get mapping key: %w", err)
	}
	key.CreatedAt, key.ExpiresAt = parseTime(created), parseTime(expires)
	return key, nil
}

func (s *Store) RevokeMappingKey(ctx context.Context, serviceID string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM service_mapping_keys WHERE service_id = ?", serviceID)
	return err
}
