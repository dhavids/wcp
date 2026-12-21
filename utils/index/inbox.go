package index

import (
	"sort"
	"strconv"
	"time"
)

const (
	inboxFile = "inbox.json"
	keysFile  = "keys.json"

	// inboxRetention is how long a posted item waits for its reader.
	inboxRetention = 30 * 24 * time.Hour
)

// InboxItem is one item another user posted: who sent it, its sealed
// label and where its sealed body is stored.
type InboxItem struct {
	ID      string    `json:"id"`
	From    string    `json:"from"`
	Label   string    `json:"label,omitempty"`
	BlobRef string    `json:"blob_ref"`
	Size    int64     `json:"size"`
	SentAt  time.Time `json:"sent_at"`
}

// Keys is a user's key pair for posts: the public key others seal to,
// and the private key sealed with the user's own key.
type Keys struct {
	Public        string `json:"public"`
	SealedPrivate string `json:"sealed_private"`
}

// inboxData is inbox.json's shape.
type inboxData struct {
	NextID int                  `json:"next_id"`
	Items  map[string]InboxItem `json:"items"`
}

// Public functions

// InboxAdd stores item in user's inbox under the next number.
func (s *Store) InboxAdd(user string, item InboxItem, now time.Time) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := s.loadInbox(user, now)
	if err != nil {
		return "", err
	}
	data.NextID++
	item.ID = strconv.Itoa(data.NextID)
	data.Items[item.ID] = item
	return item.ID, s.saveJSON(user, inboxFile, &data)
}

// InboxList returns user's live inbox items, oldest first.
func (s *Store) InboxList(user string, now time.Time) ([]InboxItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := s.loadInbox(user, now)
	if err != nil {
		return nil, err
	}
	out := make([]InboxItem, 0, len(data.Items))
	for _, item := range data.Items {
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SentAt.Before(out[j].SentAt) })
	return out, nil
}

// InboxSummary returns how many live items user's inbox holds and the
// newest one's number, 0 when it is empty. Numbers only grow, so a
// device can tell a new item by a number above the last it saw.
func (s *Store) InboxSummary(user string, now time.Time) (count, newest int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := s.loadInbox(user, now)
	if err != nil {
		return 0, 0, err
	}
	for id := range data.Items {
		if n, err := strconv.Atoi(id); err == nil && n > newest {
			newest = n
		}
	}
	return len(data.Items), newest, nil
}

// InboxGet returns one inbox item by its number.
func (s *Store) InboxGet(user, id string, now time.Time) (InboxItem, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := s.loadInbox(user, now)
	if err != nil {
		return InboxItem{}, false, err
	}
	item, ok := data.Items[id]
	return item, ok, nil
}

// InboxDelete removes one inbox item and frees its blob.
func (s *Store) InboxDelete(user, id string, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := s.loadInbox(user, now)
	if err != nil {
		return false, err
	}
	item, ok := data.Items[id]
	if !ok {
		return false, nil
	}
	removeBlob(item.BlobRef)
	delete(data.Items, id)
	return true, s.saveJSON(user, inboxFile, &data)
}

// KeysGet returns user's post keys; ok is false before they are set.
func (s *Store) KeysGet(user string) (keys Keys, ok bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.loadJSON(user, keysFile, &keys); err != nil {
		return Keys{}, false, err
	}
	return keys, keys.Public != "", nil
}

// KeysSet stores user's post keys.
func (s *Store) KeysSet(user string, keys Keys) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveJSON(user, keysFile, &keys)
}

// Helpers

// loadInbox reads user's inbox, dropping items past inboxRetention.
func (s *Store) loadInbox(user string, now time.Time) (inboxData, error) {
	var data inboxData
	if err := s.loadJSON(user, inboxFile, &data); err != nil {
		return inboxData{}, err
	}
	if data.Items == nil {
		data.Items = map[string]InboxItem{}
	}
	for id, item := range data.Items {
		if now.Sub(item.SentAt) > inboxRetention {
			removeBlob(item.BlobRef)
			delete(data.Items, id)
		}
	}
	return data, nil
}
