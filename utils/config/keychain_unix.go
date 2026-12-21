//go:build !windows

package config

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"errors"
)

// On macOS and Linux a random 32-byte file key lives in the OS
// keychain, and secrets are sealed with it under AES-GCM.

// fileKey caches the keychain's file key for this process.
var fileKey []byte

func keychainReady() error {
	_, err := loadFileKey(true)
	return err
}

func keychainSeal(plain []byte) ([]byte, error) {
	aead, err := fileCipher(true)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return aead.Seal(nonce, nonce, plain, nil), nil
}

func keychainOpen(sealed []byte) ([]byte, error) {
	aead, err := fileCipher(false)
	if err != nil {
		return nil, err
	}
	if len(sealed) < aead.NonceSize() {
		return nil, errors.New("sealed data is too short")
	}
	nonce, body := sealed[:aead.NonceSize()], sealed[aead.NonceSize():]
	return aead.Open(nil, nonce, body, nil)
}

// Helpers

func fileCipher(create bool) (cipher.AEAD, error) {
	key, err := loadFileKey(create)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// loadFileKey reads the file key from the keychain, making and storing
// one first when create is set and there is none yet.
func loadFileKey(create bool) ([]byte, error) {
	if fileKey != nil {
		return fileKey, nil
	}
	stored, err := keychainGet()
	if err == nil && stored != "" {
		key, err := hex.DecodeString(stored)
		if err != nil || len(key) != 32 {
			return nil, errors.New("the keychain's wcp entry is damaged")
		}
		fileKey = key
		return key, nil
	}
	if !create {
		return nil, errors.New("no wcp entry in the keychain")
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if err := keychainPut(hex.EncodeToString(key)); err != nil {
		return nil, err
	}
	fileKey = key
	return key, nil
}
