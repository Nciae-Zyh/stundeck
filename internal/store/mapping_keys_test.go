package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestMappingKeyStorageAndCascade(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := db.CreateService(ctx, Service{ID: "one", CreatedAt: time.Now(), UpdatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	token := "a-test-credential-that-must-never-be-stored"
	expires := time.Now().Add(time.Hour)
	if _, err := db.RotateMappingKey(ctx, "one", token, "scope", &expires); err != nil {
		t.Fatal(err)
	}
	key, err := db.MappingKey(ctx, "one")
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256([]byte(token))
	if key.ExpiresAt == nil || !bytes.Equal(key.TokenHash, hash[:]) || !key.Accepts(token, "scope", time.Now()) || key.Accepts(token, "other", time.Now()) || key.Accepts(token, "scope", *key.ExpiresAt) {
		t.Fatal("hash, scope or expiry protection failed")
	}
	if err := db.DeleteService(ctx, "one"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.MappingKey(ctx, "one"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("orphan key: %v", err)
	}
}

func TestPermanentMappingKeyPersistsAndCanBeReplaced(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()
	if err := db.CreateService(ctx, Service{ID: "one", CreatedAt: time.Now(), UpdatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if key, err := db.RotateMappingKey(ctx, "one", "permanent-token", "scope", nil); err != nil || key.ExpiresAt != nil {
		t.Fatalf("create permanent key: %+v, %v", key, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	key, err := db.MappingKey(ctx, "one")
	if err != nil {
		t.Fatal(err)
	}
	future := time.Now().AddDate(100, 0, 0)
	if key.ExpiresAt != nil || !key.Accepts("permanent-token", "scope", future) || key.Accepts("permanent-token", "other", future) || key.Accepts("wrong-token", "scope", future) {
		t.Fatal("permanent key persistence, scope or credential validation failed")
	}
	expires := time.Now().Add(time.Hour)
	if _, err := db.RotateMappingKey(ctx, "one", "replacement-token", "scope", &expires); err != nil {
		t.Fatal(err)
	}
	key, err = db.MappingKey(ctx, "one")
	if err != nil {
		t.Fatal(err)
	}
	if key.ExpiresAt == nil || key.Accepts("permanent-token", "scope", time.Now()) || !key.Accepts("replacement-token", "scope", time.Now()) || key.Accepts("replacement-token", "scope", expires) {
		t.Fatal("replacing a permanent key did not restore finite expiry")
	}
	// Invalid stored dates must not turn an expiring key into a permanent one.
	if _, err := db.db.ExecContext(ctx, "UPDATE service_mapping_keys SET expires_at = ? WHERE service_id = ?", "invalid-date", "one"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.MappingKey(ctx, "one"); err == nil {
		t.Fatal("invalid stored expiry accepted")
	}
	zero := time.Time{}
	if _, err := db.RotateMappingKey(ctx, "one", "zero-expiry-token", "scope", &zero); err != nil {
		t.Fatal(err)
	}
	key, err = db.MappingKey(ctx, "one")
	if err != nil || key.ExpiresAt == nil || key.Accepts("zero-expiry-token", "scope", time.Now()) {
		t.Fatalf("zero date treated as permanent: %+v, %v", key, err)
	}
}
