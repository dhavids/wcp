package index

import "time"

const quotaFile = "quota.json"

// DefaultQuota is a user's total storage cap absent a `server
// --set-quota` override — 1GB, across every store combined (buffer +
// permanent + temp + web).
const DefaultQuota int64 = 1 << 30

// quotaData is quota.json's shape — present only once an admin has
// overridden the default for this user.
type quotaData struct {
	MaxBytes int64 `json:"max_bytes"`
}

// Public functions

// SetQuota overrides user's total storage cap — raised or lowered,
// both directions are valid. Backs `server --set-quota`.
func (s *Store) SetQuota(user string, maxBytes int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.saveJSON(user, quotaFile, &quotaData{MaxBytes: maxBytes})
}

// Quota returns user's effective storage cap: their own override if
// one has been set, else DefaultQuota.
func (s *Store) Quota(user string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var data quotaData
	if err := s.loadJSON(user, quotaFile, &data); err != nil {
		return 0, err
	}
	if data.MaxBytes <= 0 {
		return DefaultQuota, nil
	}
	return data.MaxBytes, nil
}

// TotalUsage sums the size of every live entry across the stores and
// the inbox — the figure a quota check compares against. Calling
// PermanentList/TempList/WebList here also runs their own lazy
// eviction, so usage can't overcount something that has already
// aged out but hasn't been touched since.
func (s *Store) TotalUsage(
	user string, tempWindow time.Duration, now time.Time,
) (int64, error) {
	var total int64

	bufList, err := s.BufferList(user, tempWindow, now)
	if err != nil {
		return 0, err
	}
	for _, e := range bufList {
		total += e.Entry.Size
	}

	permList, err := s.PermanentList(user)
	if err != nil {
		return 0, err
	}
	for _, e := range permList {
		total += e.Entry.Size
	}

	tempList, err := s.TempList(user, tempWindow, now)
	if err != nil {
		return 0, err
	}
	for _, e := range tempList {
		total += e.Entry.Size
	}

	webList, err := s.WebList(user, now)
	if err != nil {
		return 0, err
	}
	for _, e := range webList {
		total += e.Entry.Size
	}

	inbox, err := s.InboxList(user, now)
	if err != nil {
		return 0, err
	}
	for _, item := range inbox {
		total += item.Size
	}
	return total, nil
}
