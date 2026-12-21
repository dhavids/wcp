package index

import "strings"

// Public functions

// Delete removes user's entry under code — a temp, permanent or share
// code, "buffer" or b2 to b5 — and frees its blob. ok is false when there was
// no such entry. A deleted p<n> number is never handed out again.
func (s *Store) Delete(user, code string) (ok bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	switch {
	case strings.HasPrefix(strings.ToLower(code), "b"):
		return s.dropBufferPush(user, strings.ToLower(code))
	// Codes from before codes were lowercase start with a capital
	case strings.HasPrefix(strings.ToLower(code), "p"):
		var data permanentData
		if err := s.loadJSON(user, permanentFile, &data); err != nil {
			return false, err
		}
		if !dropEntry(data.Entries, code) {
			return false, nil
		}
		return true, s.saveJSON(user, permanentFile, &data)
	case strings.HasPrefix(strings.ToLower(code), "s"):
		data, err := s.loadWeb(user)
		if err != nil || !dropEntry(data.Entries, code) {
			return false, err
		}
		return true, s.saveJSON(user, webFile, &data)
	}

	data, err := s.loadTemp(user)
	if err != nil || !dropEntry(data.Entries, code) {
		return false, err
	}
	delete(data.DayOf, code)
	return true, s.saveJSON(user, tempFile, &data)
}

// Helpers

// dropEntry removes code from entries and frees its blob, reporting
// whether it was there.
func dropEntry(entries map[string]Entry, code string) bool {
	e, ok := entries[code]
	if !ok {
		return false
	}
	removeBlob(e.BlobRef)
	delete(entries, code)
	return true
}
