package webapi

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// The login is encrypted with a key kept beside the database, so a copy of the
// database alone (a backup, a bug report) doesn't give access to the account.

const keySize = 32

func box(key []byte) (cipher.AEAD, error) {
	if len(key) != keySize {
		return nil, errors.New("webapi: key file is damaged")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("webapi: %w", err)
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func seal(keyFile string, plain []byte) ([]byte, error) {
	key, err := os.ReadFile(keyFile) // #nosec G304 -- operator-chosen path
	if errors.Is(err, fs.ErrNotExist) {
		key = make([]byte, keySize)
		_, _ = rand.Read(key) // never fails
		err = os.WriteFile(keyFile, key, 0o600)
	}
	if err != nil {
		return nil, fmt.Errorf("webapi: key file: %w", err)
	}
	aead, err := box(key)
	if err != nil {
		return nil, err
	}
	return aead.Seal(nil, nil, plain, nil), nil // #nosec G407 -- this AEAD generates the nonce itself
}

func open(keyFile string, sealed []byte) ([]byte, error) {
	key, err := os.ReadFile(keyFile) // #nosec G304 -- operator-chosen path
	if err != nil {
		return nil, fmt.Errorf("webapi: key file: %w", err)
	}
	aead, err := box(key)
	if err != nil {
		return nil, err
	}
	plain, err := aead.Open(nil, nil, sealed, nil)
	if err != nil {
		return nil, errors.New("webapi: stored login doesn't match the key file")
	}
	return plain, nil
}
