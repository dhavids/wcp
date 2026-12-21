// Package index is wcp-host's per-user storage layer: three JSON-backed
// stores (buffer, permanent, temp) tracking upload metadata for
// retrieval and `wcp check` — never the encrypted blob content itself.
package index

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// Entry is one upload's metadata.
type Entry struct {
	Filename   string    `json:"filename"`
	Label      string    `json:"label,omitempty"`
	BlobRef    string    `json:"blob_ref"`
	UploadedAt time.Time `json:"uploaded_at"`
	Size       int64     `json:"size"`
	// Once marks a share that works for one download
	Once bool `json:"once,omitempty"`
}

// CodeEntry pairs an Entry with the code it's stored under, for
// listing operations that need both.
type CodeEntry struct {
	Code  string
	Entry Entry
}

// Store roots all per-user index files under dir, one subdirectory per
// user.
type Store struct {
	dir string
	mu  sync.Mutex
}

// Public functions

// NewStore returns a Store rooted at dir, creating it if necessary.
func NewStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("index: %w", err)
	}
	return &Store{dir: dir}, nil
}

// CreateUser creates user's data directory, a no-op if it already
// exists — this is the one piece of per-user setup `wcp add`
// needs, so both its Docker and bare-metal paths share one
// implementation.
func (s *Store) CreateUser(user string) error {
	if err := os.MkdirAll(s.userDir(user), 0o700); err != nil {
		return fmt.Errorf("index: creating user %q: %w", user, err)
	}
	return nil
}

// Users returns every user with a data directory, sorted by name.
func (s *Store) Users() ([]string, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, fmt.Errorf("index: listing users: %w", err)
	}
	var users []string
	for _, e := range entries {
		if e.IsDir() {
			users = append(users, e.Name())
		}
	}
	sort.Strings(users)
	return users, nil
}

// HasUser reports whether user has a data directory.
func (s *Store) HasUser(user string) bool {
	info, err := os.Stat(s.userDir(user))
	return err == nil && info.IsDir()
}

// Helpers

func (s *Store) userDir(user string) string {
	return filepath.Join(s.dir, user)
}

func (s *Store) userFile(user, name string) string {
	return filepath.Join(s.userDir(user), name)
}

// loadJSON populates v from user's name file; v is left at its zero
// value (not an error) when the file doesn't exist yet.
func (s *Store) loadJSON(user, name string, v any) error {
	data, err := os.ReadFile(s.userFile(user, name))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("index: reading %s: %w", name, err)
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("index: parsing %s: %w", name, err)
	}
	return nil
}

// saveJSON writes v to user's name file atomically (write to a temp
// file, then rename) so a crash mid-write never leaves a truncated
// index behind.
func (s *Store) saveJSON(user, name string, v any) error {
	if err := os.MkdirAll(s.userDir(user), 0o700); err != nil {
		return fmt.Errorf("index: %w", err)
	}
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("index: encoding %s: %w", name, err)
	}

	path := s.userFile(user, name)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("index: writing %s: %w", name, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("index: replacing %s: %w", name, err)
	}
	return nil
}

// sortByUploadTime orders entries oldest-first, matching the order
// they were issued in.
func sortByUploadTime(entries []CodeEntry) {
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Entry.UploadedAt.Before(entries[j].Entry.UploadedAt)
	})
}

// removeBlob deletes an evicted or overwritten entry's blob file,
// freeing the space its quota usage no longer needs to count. A
// missing file isn't an error — it may already be gone.
func removeBlob(ref string) {
	if ref == "" {
		return
	}
	os.Remove(ref)
}
