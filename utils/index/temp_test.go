package index

import (
	"testing"
	"time"
)

const day = 24 * time.Hour

func TestTempCodesNameTheDay(t *testing.T) {
	s := newTestStore(t)
	mon := mustParseDay(t, "2026-01-05")
	tue := mon.Add(day)

	got := []string{
		mustAdd(t, s, mon, day), mustAdd(t, s, mon.Add(time.Hour), day),
		mustAdd(t, s, tue, day),
	}
	want := []string{"1a", "1b", "2a"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("codes %v, want %v", got, want)
		}
	}
}

// TestTempExpiresAfterRetention checks a 1-day upload resolves the next
// day and is gone the day after.
func TestTempExpiresAfterRetention(t *testing.T) {
	s := newTestStore(t)
	mon := mustParseDay(t, "2026-01-05")
	c := mustAdd(t, s, mon, day)

	if _, ok, err := s.TempGet("alice", c, day, mon.Add(day+23*time.Hour)); !ok {
		t.Fatalf("%s should resolve the next day: err=%v", c, err)
	}
	if _, ok, err := s.TempGet("alice", c, day, mon.Add(2*day)); ok || err != nil {
		t.Fatalf("%s should have expired two days on: ok=%v err=%v", c, ok, err)
	}
}

// TestTempDayCountsFromFirstUpload checks the day number keeps
// counting from the first upload, past any month.
func TestTempDayCountsFromFirstUpload(t *testing.T) {
	s := newTestStore(t)
	first := mustParseDay(t, "2026-01-05")
	mustAdd(t, s, first, day)

	if c := mustAdd(t, s, first.Add(40*day), day); c != "41a" {
		t.Fatalf("expected 41a forty days on, got %s", c)
	}
}

func TestTempLegacyCodeExpiresByUploadDay(t *testing.T) {
	s := newTestStore(t)
	mon := mustParseDay(t, "2026-01-05")
	legacy := tempData{Entries: map[string]Entry{"t3": {UploadedAt: mon}}}
	if err := s.saveJSON("alice", tempFile, &legacy); err != nil {
		t.Fatalf("saveJSON: %v", err)
	}

	if _, ok, _ := s.TempGet("alice", "t3", day, mon.Add(day)); !ok {
		t.Fatal("t3 should resolve the next day")
	}
	if _, ok, _ := s.TempGet("alice", "t3", day, mon.Add(2*day)); ok {
		t.Fatal("t3 should have expired two days on")
	}
}

func TestTempListOnlyLiveEntries(t *testing.T) {
	s := newTestStore(t)
	mon := mustParseDay(t, "2026-01-05")
	wed := mon.Add(2 * day)

	mustAdd(t, s, mon, day)
	wedCode := mustAdd(t, s, wed, day)

	list, err := s.TempList("alice", day, wed)
	if err != nil {
		t.Fatalf("TempList: %v", err)
	}
	if len(list) != 1 || list[0].Code != wedCode {
		t.Fatalf("expected only %s to survive, got %+v", wedCode, list)
	}
}

func mustAdd(t *testing.T, s *Store, now time.Time, window time.Duration) string {
	t.Helper()
	c, err := s.TempAdd("alice", Entry{UploadedAt: now}, window, now)
	if err != nil {
		t.Fatalf("TempAdd: %v", err)
	}
	return c
}

func mustParseDay(t *testing.T, s string) time.Time {
	t.Helper()
	tm, err := time.Parse("2006-01-02", s)
	if err != nil {
		t.Fatalf("parsing day %q: %v", s, err)
	}
	return tm
}
