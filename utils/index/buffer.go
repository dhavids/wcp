package index

import (
	"strconv"
	"strings"
	"time"
)

const bufferFile = "buffer.json"

// bufferKept is how many pushes the buffer holds, the newest included.
const bufferKept = 5

// bufferData is buffer.json's shape: the newest push, then the older
// ones, newest first.
type bufferData struct {
	Entry   *Entry  `json:"entry"`
	History []Entry `json:"history,omitempty"`
}

// Public functions

// BufferSet makes e the user's newest buffer push. The previous one
// moves into the history, and a push past the last bufferKept has its
// blob freed.
func (s *Store) BufferSet(user string, e Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var data bufferData
	if err := s.loadJSON(user, bufferFile, &data); err != nil {
		return err
	}
	if data.Entry != nil {
		data.History = append([]Entry{*data.Entry}, data.History...)
	}
	for len(data.History) > bufferKept-1 {
		removeBlob(data.History[len(data.History)-1].BlobRef)
		data.History = data.History[:len(data.History)-1]
	}
	data.Entry = &e
	return s.saveJSON(user, bufferFile, &data)
}

// BufferGet reads the user's newest buffer push without consuming it.
// ok is false when nothing has been buffered yet.
func (s *Store) BufferGet(user string) (entry Entry, ok bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var data bufferData
	if err := s.loadJSON(user, bufferFile, &data); err != nil {
		return Entry{}, false, err
	}
	if data.Entry == nil {
		return Entry{}, false, nil
	}
	return *data.Entry, true, nil
}

// BufferList returns the buffer's pushes, newest first: "buffer", then
// b2 to b5. Older pushes past the temp window are dropped first.
func (s *Store) BufferList(
	user string, window time.Duration, now time.Time,
) ([]CodeEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := s.loadBuffer(user, window, now)
	if err != nil {
		return nil, err
	}
	if data.Entry == nil {
		return nil, nil
	}
	out := []CodeEntry{{Code: "buffer", Entry: *data.Entry}}
	for i, e := range data.History {
		out = append(out, CodeEntry{Code: "b" + strconv.Itoa(i+2), Entry: e})
	}
	return out, nil
}

// BufferAt reads one push by its code: "buffer" for the newest, b2 to
// b5 for older ones.
func (s *Store) BufferAt(
	user, code string, window time.Duration, now time.Time,
) (Entry, bool, error) {
	list, err := s.BufferList(user, window, now)
	if err != nil {
		return Entry{}, false, err
	}
	for _, ce := range list {
		if strings.EqualFold(ce.Code, code) {
			return ce.Entry, true, nil
		}
	}
	return Entry{}, false, nil
}

// Helpers

// loadBuffer reads buffer.json, dropping and saving away older pushes
// past window. Callers hold s.mu.
func (s *Store) loadBuffer(
	user string, window time.Duration, now time.Time,
) (bufferData, error) {
	var data bufferData
	if err := s.loadJSON(user, bufferFile, &data); err != nil {
		return data, err
	}
	kept := data.History[:0]
	for _, e := range data.History {
		if now.Sub(e.UploadedAt) > window {
			removeBlob(e.BlobRef)
			continue
		}
		kept = append(kept, e)
	}
	if len(kept) == len(data.History) {
		return data, nil
	}
	data.History = kept
	return data, s.saveJSON(user, bufferFile, &data)
}

// dropBufferPush removes one push by its code and frees its blob.
// Dropping the newest makes b2 the newest. Callers hold s.mu.
func (s *Store) dropBufferPush(user, code string) (bool, error) {
	var data bufferData
	if err := s.loadJSON(user, bufferFile, &data); err != nil || data.Entry == nil {
		return false, err
	}
	if code == "buffer" {
		removeBlob(data.Entry.BlobRef)
		data.Entry = nil
		if len(data.History) > 0 {
			data.Entry = &data.History[0]
			data.History = data.History[1:]
		}
		return true, s.saveJSON(user, bufferFile, &data)
	}
	n, err := strconv.Atoi(code[1:])
	if err != nil || n < 2 || n-2 >= len(data.History) {
		return false, nil
	}
	removeBlob(data.History[n-2].BlobRef)
	data.History = append(data.History[:n-2], data.History[n-1:]...)
	return true, s.saveJSON(user, bufferFile, &data)
}
