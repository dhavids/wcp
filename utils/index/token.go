package index

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"

	"wcp/utils/config"
)

const (
	tokenFile = "token.json"
	tokenLen  = 32
)

// tokenData is token.json's shape: only the SHA-256 of the token.
type tokenData struct {
	Hash string `json:"hash"`
}

// Public functions

// NewToken issues user a fresh random access token, replacing any
// earlier one, and returns it. Only its hash is stored.
func (s *Store) NewToken(user string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	token, err := config.GenKey(tokenLen)
	if err != nil {
		return "", fmt.Errorf("index: generating token: %w", err)
	}
	data := tokenData{Hash: hashToken(token)}
	if err := s.saveJSON(user, tokenFile, &data); err != nil {
		return "", fmt.Errorf("index: storing token: %w", err)
	}
	return token, nil
}

// CheckToken reports whether token is user's current access token.
// A user with no token issued never matches.
func (s *Store) CheckToken(user, token string) bool {
	if token == "" || !s.HasUser(user) {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	var data tokenData
	if err := s.loadJSON(user, tokenFile, &data); err != nil || data.Hash == "" {
		return false
	}
	got := []byte(hashToken(token))
	return subtle.ConstantTimeCompare(got, []byte(data.Hash)) == 1
}

// Helpers

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
