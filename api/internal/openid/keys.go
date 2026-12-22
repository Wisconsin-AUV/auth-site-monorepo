package openid

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/audit"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
)

const (
	// keyLife is how long a key signs before the next one takes over.
	keyLife = 90 * 24 * time.Hour
	// keyNotice is how long a key is published before it signs, since apps keep
	// a copy of the keys for a while.
	keyNotice = 24 * time.Hour
	// keyKept is how long a key stays published after the next one takes over.
	// What it signed expires sooner, but an app can still send an old ID token to
	// say who is signing out, for as long as a session lasts.
	keyKept = 30 * 24 * time.Hour
)

// deriveKey makes a key for one purpose, so signing keys and access tokens
// don't share one.
func deriveKey(secret []byte, purpose string) ([32]byte, error) {
	b, err := hkdf.Key(sha256.New, secret, nil, "wisconsin-auv-auth "+purpose, 32)
	if err != nil {
		return [32]byte{}, fmt.Errorf("derive %s key: %w", purpose, err)
	}
	return [32]byte(b), nil
}

type signingKey struct {
	id       uuid.UUID
	activeAt time.Time
	private  *rsa.PrivateKey
}

func (k signingKey) ID() string                                  { return k.id.String() }
func (k signingKey) Key() any                                    { return k.private }
func (k signingKey) SignatureAlgorithm() jose.SignatureAlgorithm { return jose.RS256 }

type publicKey struct{ signingKey }

func (k publicKey) Key() any                           { return &k.private.PublicKey }
func (k publicKey) Algorithm() jose.SignatureAlgorithm { return jose.RS256 }
func (k publicKey) Use() string                        { return "sig" }

var (
	_ op.SigningKey = signingKey{}
	_ op.Key        = publicKey{}
)

// keyring is the signing keys, kept in memory and in the database.
type keyring struct {
	pool *pgxpool.Pool
	aead cipher.AEAD
	// keys is newest first, and never empty.
	keys atomic.Pointer[[]signingKey]
	// changing keeps an older list from landing on top of a newer one.
	changing sync.Mutex
}

func openKeyring(ctx context.Context, pool *pgxpool.Pool, secret []byte) (*keyring, error) {
	aead, err := keyCipher(secret)
	if err != nil {
		return nil, err
	}
	r := &keyring{pool: pool, aead: aead}
	return r, r.maintain(ctx)
}

func (r *keyring) all() []signingKey { return *r.keys.Load() }

// current is the key that signs now.
func (r *keyring) current() signingKey {
	keys, now := r.all(), time.Now()
	for _, k := range keys {
		if !k.activeAt.After(now) {
			return k
		}
	}
	return keys[len(keys)-1]
}

// maintain adds the next key when it's due and drops the ones nobody needs. It
// makes the first key if there are none it can read. A lost encryption key only
// costs people a new sign-in, so it isn't a reason to stay down.
func (r *keyring) maintain(ctx context.Context) error {
	return r.change(ctx, func(q *db.Queries) error {
		rows, err := q.ListSigningKeys(ctx)
		if err != nil {
			return fmt.Errorf("list signing keys: %w", err)
		}
		now := time.Now()
		for i := 1; i < len(rows); i++ {
			if rows[i-1].ActiveAt.Time.Add(keyKept).After(now) {
				continue
			}
			if err := q.DeleteSigningKey(ctx, rows[i].ID); err != nil {
				return fmt.Errorf("delete signing key: %w", err)
			}
		}
		keys := r.open(rows)
		switch {
		case len(keys) == 0:
			return r.add(ctx, q, 0)
		case !keys[0].activeAt.Add(keyLife - keyNotice).After(now):
			return r.add(ctx, q, keyNotice)
		}
		return nil
	})
}

// replace drops every key for one that signs right away. Apps fetch it when
// they see something it signed.
func (r *keyring) replace(ctx context.Context) error {
	return r.change(ctx, func(q *db.Queries) error {
		n, err := q.DeleteSigningKeys(ctx)
		if err != nil {
			return fmt.Errorf("delete signing keys: %w", err)
		}
		if err := audit.Record(ctx, q, audit.Entry{
			Action: audit.SigningKeyReplace, TargetType: audit.TargetSigningKey, Details: map[string]any{"dropped": n},
		}); err != nil {
			return err
		}
		return r.add(ctx, q, 0)
	})
}

// change runs fn in a transaction that nothing else can change keys during, and
// then uses what is in the database.
func (r *keyring) change(ctx context.Context, fn func(q *db.Queries) error) error {
	r.changing.Lock()
	defer r.changing.Unlock()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := db.New(tx)
	if err := q.LockSigningKeys(ctx); err != nil {
		return fmt.Errorf("lock signing keys: %w", err)
	}
	if err := fn(q); err != nil {
		return err
	}
	rows, err := q.ListSigningKeys(ctx)
	if err != nil {
		return fmt.Errorf("list signing keys: %w", err)
	}
	keys := r.open(rows)
	if len(keys) == 0 {
		return errors.New("no signing key can be read")
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	r.keys.Store(&keys)
	return nil
}

// add makes a key that starts signing after wait.
func (r *keyring) add(ctx context.Context, q *db.Queries, wait time.Duration) error {
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return fmt.Errorf("make signing key: %w", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		return fmt.Errorf("encode signing key: %w", err)
	}
	id := uuid.New()
	row, err := q.CreateSigningKey(ctx, db.CreateSigningKeyParams{
		ID: id,
		//nolint:gosec // the cipher makes its own random nonce
		PrivateKey:  r.aead.Seal(nil, nil, der, id[:]),
		WaitSeconds: wait.Seconds(),
	})
	if err != nil {
		return fmt.Errorf("save signing key: %w", err)
	}
	return audit.Record(ctx, q, audit.Entry{
		Action:     audit.SigningKeyAdd,
		TargetType: audit.TargetSigningKey,
		TargetID:   id.String(),
		TargetName: id.String(),
		Details:    map[string]any{"signs_from": row.ActiveAt.Time.UTC().Format(time.DateOnly)},
	})
}

// open decrypts the keys it can.
func (r *keyring) open(rows []db.SigningKey) []signingKey {
	var keys []signingKey
	for _, row := range rows {
		k, err := openKey(r.aead, row)
		if err != nil {
			slog.Warn("skipped a signing key; was AUTH_ENCRYPTION_KEY changed?", "id", row.ID, "err", err)
			continue
		}
		keys = append(keys, k)
	}
	return keys
}

func keyCipher(secret []byte) (cipher.AEAD, error) {
	key, err := deriveKey(secret, "signing keys")
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, fmt.Errorf("signing key cipher: %w", err)
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, fmt.Errorf("signing key cipher: %w", err)
	}
	return aead, nil
}

func openKey(aead cipher.AEAD, row db.SigningKey) (signingKey, error) {
	der, err := aead.Open(nil, nil, row.PrivateKey, row.ID[:])
	if err != nil {
		return signingKey{}, fmt.Errorf("decrypt: %w", err)
	}
	parsed, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return signingKey{}, fmt.Errorf("parse: %w", err)
	}
	private, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return signingKey{}, errors.New("not an RSA key")
	}
	return signingKey{id: row.ID, activeAt: row.ActiveAt.Time, private: private}, nil
}
