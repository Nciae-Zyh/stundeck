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
	CreatedAt time.Time  `json:"createdAt"`
	ExpiresAt *time.Time `json:"expiresAt"` // nil means explicitly non-expiring.
	Scope     string     `json:"-"`
	TokenHash []byte     `json:"-"`
}

func (k MappingKey) Active(scope string, now time.Time) bool {
	return k.Scope == scope && (k.ExpiresAt == nil || now.Before(*k.ExpiresAt))
}

func (k MappingKey) Accepts(token, scope string, now time.Time) bool {
	hash := sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare(hash[:], k.TokenHash) == 1 && k.Active(scope, now)
}

func (s *Store) RotateMappingKey(ctx context.Context, serviceID, token, scope string, expiresAt *time.Time) (MappingKey, error) {
	hash := sha256.Sum256([]byte(token))
	key := MappingKey{CreatedAt: time.Now().UTC(), Scope: scope}
	// An empty value explicitly represents no expiry in the existing NOT NULL
	// column. Existing timestamps (including zero dates) retain their expiry.
	expires := ""
	if expiresAt != nil {
		utc := expiresAt.UTC()
		key.ExpiresAt = &utc
		expires = timeText(utc)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO service_mapping_keys
(service_id, token_hash, scope, created_at, expires_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT(service_id) DO UPDATE SET token_hash=excluded.token_hash, scope=excluded.scope,
created_at=excluded.created_at, expires_at=excluded.expires_at`,
		serviceID, hash[:], scope, timeText(key.CreatedAt), expires)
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
	key.CreatedAt = parseTime(created)
	if expires != "" {
		parsed, err := time.Parse(time.RFC3339Nano, expires)
		if err != nil {
			return MappingKey{}, fmt.Errorf("get mapping key: invalid expiry: %w", err)
		}
		key.ExpiresAt = &parsed
	}
	return key, nil
}

func (s *Store) RevokeMappingKey(ctx context.Context, serviceID string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM service_mapping_keys WHERE service_id = ?", serviceID)
	return err
}
