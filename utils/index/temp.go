package index

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"wcp/utils/code"
)

const (
	tempFile     = "temp.json"
	startDayFile = "start_day"
)

// tempData is temp.json's shape — the live entries, the day each code
// was issued (days since 1970-01-01 UTC) and the last number given out.
type tempData struct {
	LastDay int              `json:"last_day"`
	LastN   int              `json:"last_n"`
	DayOf   map[string]int   `json:"day_of"`
	Entries map[string]Entry `json:"entries"`
}

// Public functions

// TempAdd stores e under the next free day code — the default upload
// mode. The code is the server's day, counted in UTC days from 1 on
// its first temp upload, followed by that day's upload number in
// letters (20a, 20b, … 20z, 20aa).
func (s *Store) TempAdd(
	user string, e Entry, window time.Duration, now time.Time,
) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := s.loadTemp(user)
	if err != nil {
		return "", err
	}
	expireTemp(&data, RetentionDays(window), now)
	start, ok, err := s.readStartDay()
	if err != nil {
		return "", err
	}
	if !ok {
		if start, err = s.writeStartDay(now); err != nil {
			return "", err
		}
	}

	today := dayNumber(now)
	if data.LastDay != today {
		data.LastDay, data.LastN = today, 0
	}

	// Skip codes still held, as after a clock that moved backwards
	var c string
	for {
		data.LastN++
		c = code.FormatDayCode(today-start+1, data.LastN)
		if _, taken := data.Entries[c]; !taken {
			break
		}
	}
	data.Entries[c] = e
	data.DayOf[c] = today

	if err := s.saveJSON(user, tempFile, &data); err != nil {
		return "", err
	}
	return c, nil
}

// TempGet looks up code after dropping every entry the clock now says
// has expired, so an old code stops resolving even with no uploads.
func (s *Store) TempGet(
	user, code string, window time.Duration, now time.Time,
) (entry Entry, ok bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := s.loadTemp(user)
	if err != nil {
		return Entry{}, false, err
	}
	if expireTemp(&data, RetentionDays(window), now) {
		if err := s.saveJSON(user, tempFile, &data); err != nil {
			return Entry{}, false, err
		}
	}

	entry, ok = data.Entries[code]
	return entry, ok, nil
}

// TempList returns every live entry, oldest first, for `wcp check
// temp` to select a view from — also drops expired entries first.
func (s *Store) TempList(
	user string, window time.Duration, now time.Time,
) ([]CodeEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := s.loadTemp(user)
	if err != nil {
		return nil, err
	}
	if expireTemp(&data, RetentionDays(window), now) {
		if err := s.saveJSON(user, tempFile, &data); err != nil {
			return nil, err
		}
	}

	out := make([]CodeEntry, 0, len(data.Entries))
	for code, e := range data.Entries {
		out = append(out, CodeEntry{Code: code, Entry: e})
	}
	sortByUploadTime(out)
	return out, nil
}

// TempDay returns today's day number, the one a temp upload made now
// would carry: 1 until the server's first temp upload.
func (s *Store) TempDay(now time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	start, ok, err := s.readStartDay()
	if err != nil || !ok {
		return 1, err
	}
	return dayNumber(now) - start + 1, nil
}

// RetentionDays turns a retention window into whole days, at least 1.
func RetentionDays(window time.Duration) int {
	return max(1, int(math.Ceil(window.Hours()/24)))
}

// Helpers

func (s *Store) loadTemp(user string) (tempData, error) {
	var data tempData
	if err := s.loadJSON(user, tempFile, &data); err != nil {
		return tempData{}, err
	}
	if data.DayOf == nil {
		data.DayOf = map[string]int{}
	}
	if data.Entries == nil {
		data.Entries = map[string]Entry{}
	}
	return data, nil
}

// expireTemp drops every entry issued more than days whole days before
// now, freeing its blob — an upload lives through its own day and the
// next days days. It reports whether anything was dropped.
func expireTemp(data *tempData, days int, now time.Time) bool {
	today := dayNumber(now)
	dropped := false
	for c, e := range data.Entries {
		day, ok := data.DayOf[c]
		if !ok {
			// Codes from before day codes carry only their upload time
			day = dayNumber(e.UploadedAt)
		}
		if today-day > days {
			removeBlob(e.BlobRef)
			delete(data.Entries, c)
			delete(data.DayOf, c)
			dropped = true
		}
	}
	return dropped
}

// readStartDay returns the day of the server's first temp upload,
// saved as a date in the store's start_day file; ok is false before it.
func (s *Store) readStartDay() (day int, ok bool, err error) {
	data, err := os.ReadFile(filepath.Join(s.dir, startDayFile))
	if os.IsNotExist(err) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("index: reading %s: %w", startDayFile, err)
	}
	start, err := time.Parse(time.DateOnly, strings.TrimSpace(string(data)))
	if err != nil {
		return 0, false, fmt.Errorf("index: parsing %s: %w", startDayFile, err)
	}
	return dayNumber(start), true, nil
}

// writeStartDay saves now's date as the server's first temp upload day.
func (s *Store) writeStartDay(now time.Time) (int, error) {
	date := now.UTC().Format(time.DateOnly) + "\n"
	path := filepath.Join(s.dir, startDayFile)
	if err := os.WriteFile(path, []byte(date), 0o600); err != nil {
		return 0, fmt.Errorf("index: writing %s: %w", startDayFile, err)
	}
	return dayNumber(now), nil
}

// dayNumber returns t's UTC day as days since 1970-01-01.
func dayNumber(t time.Time) int {
	return int(t.Unix() / 86400)
}
