package index

import (
	"testing"
	"time"
)

func TestSlotCount(t *testing.T) {
	cases := []struct {
		window time.Duration
		want   int
	}{
		{24 * time.Hour, 2},
		{48 * time.Hour, 3},
		{72 * time.Hour, 4},
		{time.Hour, minSlots},            // sub-day window still needs a boundary slot
		{365 * 24 * time.Hour, maxSlots}, // clamped so the digit stays one character
	}
	for _, c := range cases {
		if got := slotCount(c.window); got != c.want {
			t.Errorf("slotCount(%v) = %d, want %d", c.window, got, c.want)
		}
	}
}

func TestTempAddFirstUseIsSlotZero(t *testing.T) {
	s := newTestStore(t)
	now := mustParseDay(t, "2026-01-05")

	entry := Entry{Filename: "a.txt", UploadedAt: now}
	code, err := s.TempAdd("alice", entry, 24*time.Hour, now)
	if err != nil {
		t.Fatalf("TempAdd: %v", err)
	}
	if code != "T01" {
		t.Fatalf("expected T01, got %s", code)
	}
}

// TestTempCodeNeverDrifts is the regression test for the bug that
// motivated the whole fixed-slot redesign: a code issued on one day
// must still resolve to the same entry on a later day within its
// window, unchanged.
func TestTempCodeNeverDrifts(t *testing.T) {
	s := newTestStore(t)
	day0 := mustParseDay(t, "2026-01-05")
	day1 := day0.Add(24 * time.Hour)

	window := 48 * time.Hour // slots = 3
	code, err := s.TempAdd(
		"alice", Entry{Filename: "a.txt", UploadedAt: day0}, window, day0,
	)
	if err != nil {
		t.Fatalf("TempAdd: %v", err)
	}

	got, ok, err := s.TempGet("alice", code, window, day1)
	if err != nil {
		t.Fatalf("TempGet: %v", err)
	}
	if !ok {
		t.Fatalf("code %s stopped resolving a day later, within its window", code)
	}
	if got.Filename != "a.txt" {
		t.Fatalf("expected a.txt, got %q", got.Filename)
	}
}

// TestTempRolloverEvictsWholeSlotAtOnce walks a 24h window (slots=2)
// across four calendar days and checks slot 0's day-0 entries vanish
// exactly when the rotation reuses slot 0 on day 2, matching the
// Mon/Tue/Wed/Thu worked example in scratch.md.
func TestTempRolloverEvictsWholeSlotAtOnce(t *testing.T) {
	s := newTestStore(t)
	window := 24 * time.Hour // slots = 2
	mon := mustParseDay(t, "2026-01-05")
	tue := mon.Add(24 * time.Hour)
	wed := mon.Add(48 * time.Hour)

	monEntry := Entry{Filename: "mon.txt", UploadedAt: mon}
	monCode, err := s.TempAdd("alice", monEntry, window, mon)
	if err != nil {
		t.Fatalf("TempAdd mon: %v", err)
	}
	if monCode != "T01" {
		t.Fatalf("expected mon's upload in slot 0, got %s", monCode)
	}

	tueEntry := Entry{Filename: "tue.txt", UploadedAt: tue}
	tueCode, err := s.TempAdd("alice", tueEntry, window, tue)
	if err != nil {
		t.Fatalf("TempAdd tue: %v", err)
	}
	if tueCode != "T11" {
		t.Fatalf("expected tue's upload in slot 1, got %s", tueCode)
	}

	// Still within window on day 1 (tue) — mon's code must still resolve.
	if _, ok, err := s.TempGet("alice", monCode, window, tue); err != nil || !ok {
		t.Fatalf("mon's code should still resolve on tue: ok=%v err=%v", ok, err)
	}

	// Wed rolls slot 0 back around — mon's slot-0 entry evicts (its seq
	// counter resets with it), tue's slot-1 entry survives (it isn't
	// the slot being reused yet).
	wedEntry := Entry{Filename: "wed.txt", UploadedAt: wed}
	wedCode, err := s.TempAdd("alice", wedEntry, window, wed)
	if err != nil {
		t.Fatalf("TempAdd wed: %v", err)
	}
	if wedCode != "T01" {
		t.Fatalf(
			"expected wed's upload to reuse slot 0 as its first entry, got %s", wedCode,
		)
	}

	// mon's code and wed's code collide as strings (both "T01", since
	// slot 0's seq counter reset with the eviction) — what matters is
	// that the lookup now returns wed's entry, not mon's stale one.
	got, ok, err := s.TempGet("alice", monCode, window, wed)
	if err != nil || !ok {
		t.Fatalf("expected T01 to resolve (to wed's entry) on wed: ok=%v err=%v", ok, err)
	}
	if got.Filename != "wed.txt" {
		t.Fatalf(
			"expected mon's evicted entry to be replaced by wed's, got %q", got.Filename,
		)
	}
	if _, ok, err := s.TempGet("alice", tueCode, window, wed); err != nil || !ok {
		t.Fatalf("tue's code should still resolve on wed: ok=%v err=%v", ok, err)
	}
}

func TestTempGetMissingCode(t *testing.T) {
	s := newTestStore(t)
	now := mustParseDay(t, "2026-01-05")

	_, ok, err := s.TempGet("alice", "T05", 24*time.Hour, now)
	if err != nil {
		t.Fatalf("TempGet: %v", err)
	}
	if ok {
		t.Fatal("expected no entry for a code that was never issued")
	}
}

func TestTempListOnlyLiveEntries(t *testing.T) {
	s := newTestStore(t)
	window := 24 * time.Hour
	mon := mustParseDay(t, "2026-01-05")
	wed := mon.Add(48 * time.Hour)

	monEntry := Entry{Filename: "mon.txt", UploadedAt: mon}
	if _, err := s.TempAdd("alice", monEntry, window, mon); err != nil {
		t.Fatalf("TempAdd: %v", err)
	}
	wedEntry := Entry{Filename: "wed.txt", UploadedAt: wed}
	if _, err := s.TempAdd("alice", wedEntry, window, wed); err != nil {
		t.Fatalf("TempAdd: %v", err)
	}

	list, err := s.TempList("alice", window, wed)
	if err != nil {
		t.Fatalf("TempList: %v", err)
	}
	if len(list) != 1 || list[0].Entry.Filename != "wed.txt" {
		t.Fatalf("expected only wed's entry to survive, got %+v", list)
	}
}

func mustParseDay(t *testing.T, s string) time.Time {
	t.Helper()
	tm, err := time.Parse("2006-01-02", s)
	if err != nil {
		t.Fatalf("parsing day %q: %v", s, err)
	}
	return tm
}
