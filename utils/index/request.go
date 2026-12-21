package index

import (
	"fmt"
	"sort"
	"time"
)

const (
	requestFile = "requests.json"

	// requestKeep is how long a used or expired upload link stays
	// listed, so `wcp request list` can say what became of it.
	requestKeep = 7 * 24 * time.Hour
)

// UploadRequest is an upload link: someone without a login can send
// one file into the user's inbox through it, once, before it expires.
type UploadRequest struct {
	Code     string    `json:"code"`
	Note     string    `json:"note,omitempty"`
	MaxBytes int64     `json:"max_bytes"`
	Created  time.Time `json:"created"`
	Expires  time.Time `json:"expires"`
	Used     time.Time `json:"used,omitzero"`
}

// requestData is requests.json's shape.
type requestData struct {
	Requests map[string]UploadRequest `json:"requests"`
}

// Public functions

// Open reports whether the link can still take its upload.
func (r UploadRequest) Open(now time.Time) bool {
	return r.Used.IsZero() && now.Before(r.Expires)
}

// RequestAdd stores a new upload link for user under a random "r" +
// 6 lowercase-alphanumeric code, and returns it.
func (s *Store) RequestAdd(
	user string, r UploadRequest, now time.Time,
) (UploadRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := s.loadRequests(user, now)
	if err != nil {
		return UploadRequest{}, err
	}
	for i := 0; ; i++ {
		if i == maxWebCodeAttempts {
			return UploadRequest{}, fmt.Errorf(
				"index: no free upload link code after %d attempts", i)
		}
		suffix, err := randomWebSuffix()
		if err != nil {
			return UploadRequest{}, err
		}
		if _, taken := data.Requests["r"+suffix]; !taken {
			r.Code = "r" + suffix
			break
		}
	}
	r.Created = now
	data.Requests[r.Code] = r
	return r, s.saveJSON(user, requestFile, &data)
}

// RequestGet returns user's upload link code while it can still be
// used.
func (s *Store) RequestGet(
	user, code string, now time.Time,
) (UploadRequest, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := s.loadRequests(user, now)
	if err != nil {
		return UploadRequest{}, false, err
	}
	r, ok := data.Requests[code]
	return r, ok && r.Open(now), nil
}

// RequestUse marks the link used and returns it, if it was still
// open: the one upload it allows has arrived, whatever becomes of it.
func (s *Store) RequestUse(
	user, code string, now time.Time,
) (UploadRequest, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := s.loadRequests(user, now)
	if err != nil {
		return UploadRequest{}, false, err
	}
	r, ok := data.Requests[code]
	if !ok || !r.Open(now) {
		return UploadRequest{}, false, nil
	}
	r.Used = now
	data.Requests[code] = r
	return r, true, s.saveJSON(user, requestFile, &data)
}

// RequestList returns user's upload links, newest first, including
// used and expired ones for a week.
func (s *Store) RequestList(user string, now time.Time) ([]UploadRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := s.loadRequests(user, now)
	if err != nil {
		return nil, err
	}
	list := make([]UploadRequest, 0, len(data.Requests))
	for _, r := range data.Requests {
		list = append(list, r)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Created.After(list[j].Created) })
	return list, nil
}

// RequestDelete removes one of user's upload links, reporting whether
// it existed.
func (s *Store) RequestDelete(user, code string, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := s.loadRequests(user, now)
	if err != nil {
		return false, err
	}
	if _, ok := data.Requests[code]; !ok {
		return false, nil
	}
	delete(data.Requests, code)
	return true, s.saveJSON(user, requestFile, &data)
}

// Helpers

// loadRequests reads requests.json, dropping links that closed more
// than requestKeep ago.
func (s *Store) loadRequests(user string, now time.Time) (requestData, error) {
	var data requestData
	if err := s.loadJSON(user, requestFile, &data); err != nil {
		return data, err
	}
	if data.Requests == nil {
		data.Requests = map[string]UploadRequest{}
	}
	for code, r := range data.Requests {
		closed := r.Expires
		if !r.Used.IsZero() {
			closed = r.Used
		}
		if now.Sub(closed) > requestKeep {
			delete(data.Requests, code)
		}
	}
	return data, nil
}
