package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
)

// maxSecrets lets one be replaced while the app still uses the other.
const maxSecrets = 2

// ErrWrongSecret means whoever asked isn't the app they say they are.
var ErrWrongSecret = errors.New("wrong client ID or secret")

func hashSecret(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}

func addSecret(ctx context.Context, q *db.Queries, appID uuid.UUID) (string, db.AddAppSecretRow, error) {
	raw := make([]byte, 32)
	// Never fails: Go ends the program if the system has no randomness.
	_, _ = rand.Read(raw)
	secret := base64.RawURLEncoding.EncodeToString(raw)
	row, err := q.AddAppSecret(ctx, db.AddAppSecretParams{AppID: appID, SecretHash: hashSecret(secret)})
	if err != nil {
		return "", row, fmt.Errorf("add secret: %w", err)
	}
	return secret, row, nil
}

// CheckSecret returns ErrWrongSecret unless secret is one of the app's.
func CheckSecret(ctx context.Context, q *db.Queries, appID uuid.UUID, secret string) error {
	hashes, err := q.ListAppSecretHashes(ctx, appID)
	if err != nil {
		return fmt.Errorf("load secrets: %w", err)
	}
	got := hashSecret(secret)
	var match int
	for _, h := range hashes {
		match |= subtle.ConstantTimeCompare(h, got)
	}
	if match != 1 {
		return ErrWrongSecret
	}
	return nil
}

// ConnectInternal gives this site's own app a new secret, which only this
// process ever knows, and callback as its only return address.
func ConnectInternal(ctx context.Context, pool *pgxpool.Pool, callback string) (clientID, secret string, err error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return "", "", fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := db.New(tx)
	a, err := q.LockInternalApp(ctx)
	if err != nil {
		return "", "", fmt.Errorf("load this site's app: %w", err)
	}
	if err := saveURIs(ctx, q, a, Settings{SignInURIs: []string{callback}}); err != nil {
		return "", "", err
	}
	if err := q.DeleteAppSecrets(ctx, a.ID); err != nil {
		return "", "", fmt.Errorf("delete old secrets: %w", err)
	}
	if secret, _, err = addSecret(ctx, q, a.ID); err != nil {
		return "", "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", "", fmt.Errorf("commit: %w", err)
	}
	return a.ID.String(), secret, nil
}
