package index

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"os"
	"time"
)

const (
	browserFile = "browsers.json"

	// MaxPinTries is how many wrong PINs in a row sign a browser out.
	MaxPinTries = 5

	maxBrowsers = 20
)

// browser is one signed-in browser: the hash of its PIN and the secret
// that, with the PIN, opens the login the browser keeps.
type browser struct {
	Salt     string    `json:"salt"`
	PinHash  string    `json:"pin_hash"`
	Secret   string    `json:"secret"`
	Failures int       `json:"failures"`
	LastUsed time.Time `json:"last_used"`
}

type browserData struct {
	Browsers map[string]browser `json:"browsers"`
}

// Public functions

// BrowserAdd signs a new browser in for user with pin and returns its id
// and secret, dropping the least recently used browser past maxBrowsers.
func (s *Store) BrowserAdd(
	user, pin string, now time.Time,
) (id, secret string, err error) {
	wrap := func(err error) error {
		return fmt.Errorf("index: signing a browser in for %s: %w", user, err)
	}
	if id, err = randomHex(16); err != nil {
		return "", "", wrap(err)
	}
	if secret, err = randomHex(32); err != nil {
		return "", "", wrap(err)
	}
	salt, err := randomHex(16)
	if err != nil {
		return "", "", wrap(err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := s.loadBrowsers(user)
	if err != nil {
		return "", "", wrap(err)
	}
	// Drop the least recently used browsers past maxBrowsers
	for len(data.Browsers) >= maxBrowsers {
		oldest := ""
		for other, b := range data.Browsers {
			if oldest == "" || b.LastUsed.Before(data.Browsers[oldest].LastUsed) {
				oldest = other
			}
		}
		delete(data.Browsers, oldest)
	}
	data.Browsers[id] = browser{
		Salt: salt, PinHash: hashPin(salt, pin), Secret: secret, LastUsed: now,
	}
	if err := s.saveJSON(user, browserFile, &data); err != nil {
		return "", "", wrap(err)
	}
	return id, secret, nil
}

// BrowserUnlock checks pin for user's browser id and returns its secret.
// A wrong PIN returns the tries left; the last one removes the browser.
// known is false when there is no such browser.
func (s *Store) BrowserUnlock(
	user, id, pin string, now time.Time,
) (secret string, left int, known bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := s.loadBrowsers(user)
	if err != nil {
		return "", 0, false, fmt.Errorf("index: unlocking a browser: %w", err)
	}
	b, ok := data.Browsers[id]
	if !ok {
		return "", 0, false, nil
	}

	match := subtle.ConstantTimeCompare(
		[]byte(hashPin(b.Salt, pin)), []byte(b.PinHash),
	) == 1
	if match {
		b.Failures, b.LastUsed, secret = 0, now, b.Secret
		data.Browsers[id] = b
	} else if b.Failures++; b.Failures >= MaxPinTries {
		delete(data.Browsers, id)
	} else {
		data.Browsers[id] = b
		left = MaxPinTries - b.Failures
	}
	if err := s.saveJSON(user, browserFile, &data); err != nil {
		return "", 0, false, fmt.Errorf("index: unlocking a browser: %w", err)
	}
	return secret, left, true, nil
}

// BrowserRemove signs user's browser id out; an unknown id is a no-op.
func (s *Store) BrowserRemove(user, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := s.loadBrowsers(user)
	if err != nil {
		return fmt.Errorf("index: signing a browser out: %w", err)
	}
	if _, ok := data.Browsers[id]; !ok {
		return nil
	}
	delete(data.Browsers, id)
	if err := s.saveJSON(user, browserFile, &data); err != nil {
		return fmt.Errorf("index: signing a browser out: %w", err)
	}
	return nil
}

// BrowsersClear signs every one of user's browsers out.
func (s *Store) BrowsersClear(user string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := os.Remove(s.userFile(user, browserFile))
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("index: signing browsers out: %w", err)
	}
	return nil
}

// Helpers

func (s *Store) loadBrowsers(user string) (browserData, error) {
	var data browserData
	if err := s.loadJSON(user, browserFile, &data); err != nil {
		return browserData{}, fmt.Errorf("loading browsers: %w", err)
	}
	if data.Browsers == nil {
		data.Browsers = map[string]browser{}
	}
	return data, nil
}

func hashPin(salt, pin string) string {
	sum := sha256.Sum256([]byte(salt + ":" + pin))
	return hex.EncodeToString(sum[:])
}

func randomHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generating random id: %w", err)
	}
	return hex.EncodeToString(buf), nil
}
