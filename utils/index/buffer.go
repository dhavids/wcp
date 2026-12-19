package index

const bufferFile = "buffer.json"

// bufferData is buffer.json's shape — a single slot, not a list.
type bufferData struct {
	Entry *Entry `json:"entry"`
}

// Public functions

// BufferSet overwrites user's single buffer slot — `wcpc`'s
// behavior. Frees the slot's previous blob, if any, since nothing
// else can ever reach it again.
func (s *Store) BufferSet(user string, e Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var old bufferData
	if err := s.loadJSON(user, bufferFile, &old); err != nil {
		return err
	}
	if old.Entry != nil {
		removeBlob(old.Entry.BlobRef)
	}

	data := bufferData{Entry: &e}
	return s.saveJSON(user, bufferFile, &data)
}

// BufferGet reads user's buffer slot without consuming it — `wcpp`/
// `wcpv`'s behavior. ok is false when nothing has been buffered yet.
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
