package index

import (
	"crypto/rand"
	"fmt"
	"time"
)

const (
	webFile = "web.json"

	// webRetention is fixed, not server-configurable like the temp
	// window — a web upload always expires in exactly 24h.
	webRetention = 24 * time.Hour

	// webCodeLen is the random part's length: 6 lowercase letters or
	// digits, 36^6 (~2.2B) possibilities.
	webCodeLen = 6

	// webCodeAlphabet is deliberately *not* full base64 — no "-"/"_",
	// even though those are in base64's own URL-safe alphabet. The
	// client splits a "<code>-<key>" retrieval argument on the first
	// "-"; a code containing one would silently truncate itself there.
	webCodeAlphabet = "abcdefghijklmnopqrstuvwxyz0123456789"

	// maxWebCodeAttempts bounds how many times WebAdd retries a
	// collision against this user's own currently-live entries before
	// giving up.
	maxWebCodeAttempts = 20
)

// webData is web.json's shape.
type webData struct {
	Entries map[string]Entry `json:"entries"`
}

// Public functions

// WebAdd stores e under a random "s" + 6 lowercase-alphanumeric
// code — the web upload form's only path (it needs an account;
// there's no anonymous mode). Evicts anything past the fixed 24h
// window first, then retries on a collision against this user's
// remaining *live* entries. That's a check, not a guarantee: it only
// rules out clashing with something still resolvable right now, not
// global uniqueness forever — a code can't be reserved the way `P<n>`
// is, since there's no counter here to hand out the next slot.
func (s *Store) WebAdd(user string, e Entry, now time.Time) (code string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := s.loadWeb(user)
	if err != nil {
		return "", err
	}
	evictExpiredWeb(&data, now)

	code, err = freeWebCode(data.Entries)
	if err != nil {
		return "", err
	}

	data.Entries[code] = e
	if err := s.saveJSON(user, webFile, &data); err != nil {
		return "", err
	}
	return code, nil
}

// WebGet looks up code by a flat lookup, after evicting anything past
// the fixed 24h window — the lazy-rollover pattern the other stores
// use, just on a per-entry timestamp instead of a slot.
func (s *Store) WebGet(
	user, code string, now time.Time,
) (entry Entry, ok bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := s.loadWeb(user)
	if err != nil {
		return Entry{}, false, err
	}
	evictExpiredWeb(&data, now)
	if err := s.saveJSON(user, webFile, &data); err != nil {
		return Entry{}, false, err
	}

	entry, ok = data.Entries[code]
	return entry, ok, nil
}

// WebTake looks up a share for download. A one-download share is used
// up in the same step: its entry stays, without a blob, until it
// expires, so a later fetch finds it opened. The caller frees the blob
// of the entry it gets back once it has sent it.
func (s *Store) WebTake(
	user, code string, now time.Time,
) (entry Entry, ok bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := s.loadWeb(user)
	if err != nil {
		return Entry{}, false, err
	}
	evictExpiredWeb(&data, now)
	entry, ok = data.Entries[code]
	if ok && entry.Once && entry.BlobRef != "" {
		data.Entries[code] = Entry{UploadedAt: entry.UploadedAt, Once: true}
	}
	if err := s.saveJSON(user, webFile, &data); err != nil {
		return Entry{}, false, err
	}
	return entry, ok, nil
}

// WebList returns every live web entry, oldest first — also runs the
// lazy eviction first. Used by TotalUsage; there's no `wcp check`
// surface for web uploads.
func (s *Store) WebList(user string, now time.Time) ([]CodeEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := s.loadWeb(user)
	if err != nil {
		return nil, err
	}
	evictExpiredWeb(&data, now)
	if err := s.saveJSON(user, webFile, &data); err != nil {
		return nil, err
	}

	out := make([]CodeEntry, 0, len(data.Entries))
	for code, e := range data.Entries {
		out = append(out, CodeEntry{Code: code, Entry: e})
	}
	sortByUploadTime(out)
	return out, nil
}

// Helpers

func (s *Store) loadWeb(user string) (webData, error) {
	var data webData
	if err := s.loadJSON(user, webFile, &data); err != nil {
		return webData{}, err
	}
	if data.Entries == nil {
		data.Entries = map[string]Entry{}
	}
	return data, nil
}

func evictExpiredWeb(data *webData, now time.Time) {
	for code, e := range data.Entries {
		if now.Sub(e.UploadedAt) > webRetention {
			removeBlob(e.BlobRef)
			delete(data.Entries, code)
		}
	}
}

// freeWebCode draws random codes until one isn't already in live,
// giving up after maxWebCodeAttempts.
func freeWebCode(live map[string]Entry) (string, error) {
	for i := 0; i < maxWebCodeAttempts; i++ {
		suffix, err := randomWebSuffix()
		if err != nil {
			return "", err
		}
		candidate := "s" + suffix
		if _, exists := live[candidate]; !exists {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("index: no free web code after %d attempts", maxWebCodeAttempts)
}

// randomWebSuffix returns webCodeLen characters drawn from
// webCodeAlphabet, using rejection sampling so every character stays
// equally likely — same approach as config.GenKey.
func randomWebSuffix() (string, error) {
	const maxUnbiased = 256 - 256%len(webCodeAlphabet)

	out := make([]byte, 0, webCodeLen)
	buf := make([]byte, 1)
	for len(out) < webCodeLen {
		if _, err := rand.Read(buf); err != nil {
			return "", fmt.Errorf("index: generating web code: %w", err)
		}
		if int(buf[0]) >= maxUnbiased {
			continue
		}
		out = append(out, webCodeAlphabet[int(buf[0])%len(webCodeAlphabet)])
	}
	return string(out), nil
}
