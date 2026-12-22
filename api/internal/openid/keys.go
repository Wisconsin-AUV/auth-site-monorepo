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

	"github.com/go-jose/go-jose/v4"
	"github.com/google/uuid"
	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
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
	id      uuid.UUID
	private *rsa.PrivateKey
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

// loadKeys returns the signing keys, newest first, making one if there are
// none it can read. A lost encryption key only costs people a new sign-in, so
// it isn't a reason to stay down.
func loadKeys(ctx context.Context, q *db.Queries, secret []byte) ([]signingKey, error) {
	aead, err := keyCipher(secret)
	if err != nil {
		return nil, err
	}
	rows, err := q.ListSigningKeys(ctx)
	if err != nil {
		return nil, fmt.Errorf("list signing keys: %w", err)
	}
	var keys []signingKey
	for _, row := range rows {
		k, err := openKey(aead, row)
		if err != nil {
			slog.Warn("skipped a signing key; was AUTH_ENCRYPTION_KEY changed?", "id", row.ID, "err", err)
			continue
		}
		keys = append(keys, k)
	}
	if len(keys) > 0 {
		return keys, nil
	}

	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, fmt.Errorf("make signing key: %w", err)
	}
	k := signingKey{id: uuid.New(), private: private}
	der, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		return nil, fmt.Errorf("encode signing key: %w", err)
	}
	//nolint:gosec // the cipher makes its own random nonce
	sealed := aead.Seal(nil, nil, der, k.id[:])
	if err := q.CreateSigningKey(ctx, db.CreateSigningKeyParams{ID: k.id, PrivateKey: sealed}); err != nil {
		return nil, fmt.Errorf("save signing key: %w", err)
	}
	return []signingKey{k}, nil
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
	return signingKey{id: row.ID, private: private}, nil
}
