package index

import "fmt"

const permanentFile = "permanent.json"

// permanentData is permanent.json's shape — a monotonic counter plus
// the entries it has assigned, keyed by their full code ("p7").
type permanentData struct {
	NextN   int              `json:"next_n"`
	Entries map[string]Entry `json:"entries"`
}

// Public functions

// PermanentAdd stores e under the next unused "p<n>" code — `wcp -p`'s
// behavior. n never resets and is never reused, even after a delete.
func (s *Store) PermanentAdd(user string, e Entry) (code string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var data permanentData
	if err := s.loadJSON(user, permanentFile, &data); err != nil {
		return "", err
	}
	if data.Entries == nil {
		data.Entries = map[string]Entry{}
	}

	code = fmt.Sprintf("p%d", data.NextN)
	data.Entries[code] = e
	data.NextN++

	if err := s.saveJSON(user, permanentFile, &data); err != nil {
		return "", err
	}
	return code, nil
}

// PermanentGet looks up code by a flat lookup — no counter math.
func (s *Store) PermanentGet(user, code string) (entry Entry, ok bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var data permanentData
	if err := s.loadJSON(user, permanentFile, &data); err != nil {
		return Entry{}, false, err
	}
	entry, ok = data.Entries[code]
	return entry, ok, nil
}

// PermanentList returns every entry, oldest first, for `wcp check
// perm` to select a view from.
func (s *Store) PermanentList(user string) ([]CodeEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var data permanentData
	if err := s.loadJSON(user, permanentFile, &data); err != nil {
		return nil, err
	}

	out := make([]CodeEntry, 0, len(data.Entries))
	for code, e := range data.Entries {
		out = append(out, CodeEntry{Code: code, Entry: e})
	}
	sortByUploadTime(out)
	return out, nil
}
