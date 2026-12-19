package index

import (
	"fmt"
	"math"
	"strconv"
	"time"
)

const (
	tempFile = "temp.json"

	// minSlots keeps a slot from being reused the same day it was assigned.
	minSlots = 2
)

// tempData is temp.json's shape — the current slot rotation, the entries
// it holds and the slot each code was issued in.
type tempData struct {
	Slots       int              `json:"slots"`
	CurrentDay  time.Time        `json:"current_day"`
	CurrentSlot int              `json:"current_slot"`
	LastN       int              `json:"last_n"`
	SlotOf      map[string]int   `json:"slot_of"`
	Entries     map[string]Entry `json:"entries"`
}

// Public functions

// TempAdd stores e under the next free t<n> code, in the current slot —
// the default upload mode. Numbering restarts at t1 once every earlier
// entry has expired. window sizes the slot rotation (see slotCount); now
// drives rollover, so a stale slot evicts before the new entry lands.
func (s *Store) TempAdd(
	user string, e Entry, window time.Duration, now time.Time,
) (code string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := s.loadTemp(user)
	if err != nil {
		return "", err
	}
	rolloverTemp(&data, slotCount(window), now)

	if len(data.Entries) == 0 {
		data.LastN = 0
	}
	// Skip numbers still held by codes from the older T<slot><seq> format
	for {
		data.LastN++
		code = fmt.Sprintf("t%d", data.LastN)
		if _, taken := data.Entries[code]; !taken {
			break
		}
	}
	data.Entries[code] = e
	data.SlotOf[code] = data.CurrentSlot

	if err := s.saveJSON(user, tempFile, &data); err != nil {
		return "", err
	}
	return code, nil
}

// TempGet looks up code by a flat lookup, after first running any
// rollover the clock now implies — a slot that has rotated past its
// window stops resolving even if nothing was uploaded in the
// meantime (see the lazy-rollover-on-reads decision).
func (s *Store) TempGet(
	user, code string, window time.Duration, now time.Time,
) (entry Entry, ok bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := s.loadTemp(user)
	if err != nil {
		return Entry{}, false, err
	}
	rolloverTemp(&data, slotCount(window), now)
	if err := s.saveJSON(user, tempFile, &data); err != nil {
		return Entry{}, false, err
	}

	entry, ok = data.Entries[code]
	return entry, ok, nil
}

// TempList returns every live entry, oldest first, for `wcp check
// temp` to select a view from — also runs the lazy rollover first.
func (s *Store) TempList(
	user string, window time.Duration, now time.Time,
) ([]CodeEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := s.loadTemp(user)
	if err != nil {
		return nil, err
	}
	rolloverTemp(&data, slotCount(window), now)
	if err := s.saveJSON(user, tempFile, &data); err != nil {
		return nil, err
	}

	out := make([]CodeEntry, 0, len(data.Entries))
	for code, e := range data.Entries {
		out = append(out, CodeEntry{Code: code, Entry: e})
	}
	sortByUploadTime(out)
	return out, nil
}

// slotCount sizes the rotation for a retention window: one slot per
// day the window spans, plus one boundary slot, at least minSlots.
func slotCount(window time.Duration) int {
	days := int(math.Ceil(window.Hours() / 24))
	if days+1 < minSlots {
		return minSlots
	}
	return days + 1
}

// Helpers

func (s *Store) loadTemp(user string) (tempData, error) {
	var data tempData
	if err := s.loadJSON(user, tempFile, &data); err != nil {
		return tempData{}, err
	}
	if data.SlotOf == nil {
		data.SlotOf = map[string]int{}
	}
	if data.Entries == nil {
		data.Entries = map[string]Entry{}
	}
	return data, nil
}

// rolloverTemp advances data's slot rotation to match now, evicting
// each slot it passes through along the way — a slot's entries are
// dropped the moment the rotation comes back around to reuse that
// slot number, not on any per-entry timestamp check. slots is the
// rotation size implied by the currently configured retention window;
// a change in slots (the window was reconfigured via `wcp
// admin retention`) takes effect for future rollovers without
// retroactively touching entries already in slots that still exist
// under the new count.
func rolloverTemp(data *tempData, slots int, now time.Time) {
	today := truncateToDay(now)

	if data.Slots == 0 {
		data.Slots = slots
		data.CurrentDay = today
		data.CurrentSlot = 0
		return
	}
	data.Slots = slots

	elapsed := daysBetween(data.CurrentDay, today)
	for i := 0; i < elapsed; i++ {
		data.CurrentSlot = (data.CurrentSlot + 1) % data.Slots
		evictSlot(data, data.CurrentSlot)
	}
	if elapsed > 0 {
		data.CurrentDay = today
	}
}

// evictSlot drops every entry whose code was issued under slot,
// freeing each one's blob file.
func evictSlot(data *tempData, slot int) {
	for code, e := range data.Entries {
		if slotOf(data, code) == slot {
			removeBlob(e.BlobRef)
			delete(data.Entries, code)
			delete(data.SlotOf, code)
		}
	}
}

// slotOf returns the slot code was issued in. Codes from before SlotOf
// existed carry it as their first digit (T<slot><seq>).
func slotOf(data *tempData, code string) int {
	if slot, ok := data.SlotOf[code]; ok {
		return slot
	}
	if len(code) < 2 || code[0] != 'T' {
		return -1
	}
	n, err := strconv.Atoi(string(code[1]))
	if err != nil {
		return -1
	}
	return n
}

func truncateToDay(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// daysBetween returns how many calendar days after came from before,
// 0 if after isn't later (a clock that moved backwards never evicts).
func daysBetween(before, after time.Time) int {
	days := int(math.Round(after.Sub(before).Hours() / 24))
	if days < 0 {
		return 0
	}
	return days
}
