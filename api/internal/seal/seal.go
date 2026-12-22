// Package seal makes keys from AUTH_ENCRYPTION_KEY, for what the database and
// its backups mustn't show.
package seal

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"fmt"
)

// Key makes a key for one purpose, so that no two purposes share one.
func Key(secret []byte, purpose string) ([32]byte, error) {
	b, err := hkdf.Key(sha256.New, secret, nil, "wisconsin-auv-auth "+purpose, 32)
	if err != nil {
		return [32]byte{}, fmt.Errorf("derive %s key: %w", purpose, err)
	}
	return [32]byte(b), nil
}

// Cipher encrypts for one purpose. It makes its own nonces.
func Cipher(secret []byte, purpose string) (cipher.AEAD, error) {
	key, err := Key(secret, purpose)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, fmt.Errorf("%s cipher: %w", purpose, err)
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, fmt.Errorf("%s cipher: %w", purpose, err)
	}
	return aead, nil
}
