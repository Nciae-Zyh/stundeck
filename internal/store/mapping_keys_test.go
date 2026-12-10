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
	if _, err := db.RotateMappingKey(ctx, "one", token, "scope", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	key, err := db.MappingKey(ctx, "one")
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256([]byte(token))
	if !bytes.Equal(key.TokenHash, hash[:]) || !key.Accepts(token, "scope", time.Now()) || key.Accepts(token, "other", time.Now()) || key.Accepts(token, "scope", key.ExpiresAt) {
		t.Fatal("hash, scope or expiry protection failed")
	}
	if err := db.DeleteService(ctx, "one"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.MappingKey(ctx, "one"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("orphan key: %v", err)
	}
}
