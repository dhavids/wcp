package index

import (
	"testing"
	"time"
)

func TestPermanentAddNeverReuses(t *testing.T) {
	s := newTestStore(t)
	now := time.Now()

	first, err := s.PermanentAdd("alice", Entry{Filename: "a.txt", UploadedAt: now})
	if err != nil {
		t.Fatalf("PermanentAdd: %v", err)
	}
	if first != "P0" {
		t.Fatalf("expected P0, got %s", first)
	}

	second, err := s.PermanentAdd("alice", Entry{Filename: "b.txt", UploadedAt: now})
	if err != nil {
		t.Fatalf("PermanentAdd: %v", err)
	}
	if second != "P1" {
		t.Fatalf("expected P1, got %s", second)
	}
}

func TestPermanentGetFlatLookup(t *testing.T) {
	s := newTestStore(t)
	now := time.Now()

	code, err := s.PermanentAdd("alice", Entry{Filename: "a.txt", UploadedAt: now})
	if err != nil {
		t.Fatalf("PermanentAdd: %v", err)
	}

	got, ok, err := s.PermanentGet("alice", code)
	if err != nil {
		t.Fatalf("PermanentGet: %v", err)
	}
	if !ok || got.Filename != "a.txt" {
		t.Fatalf("expected a.txt, got %+v ok=%v", got, ok)
	}

	_, ok, err = s.PermanentGet("alice", "P99")
	if err != nil {
		t.Fatalf("PermanentGet: %v", err)
	}
	if ok {
		t.Fatal("expected no entry for an unassigned code")
	}
}

func TestPermanentListOrdersByUploadTime(t *testing.T) {
	s := newTestStore(t)
	now := time.Now()

	older := Entry{Filename: "old.txt", UploadedAt: now.Add(-time.Hour)}
	newer := Entry{Filename: "new.txt", UploadedAt: now}

	// Added out of chronological order on purpose.
	if _, err := s.PermanentAdd("alice", newer); err != nil {
		t.Fatalf("PermanentAdd: %v", err)
	}
	if _, err := s.PermanentAdd("alice", older); err != nil {
		t.Fatalf("PermanentAdd: %v", err)
	}

	list, err := s.PermanentList("alice")
	if err != nil {
		t.Fatalf("PermanentList: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(list))
	}
	if list[0].Entry.Filename != "old.txt" || list[1].Entry.Filename != "new.txt" {
		t.Fatalf("expected oldest-first order, got %+v", list)
	}
}

func TestPermanentPerUserIsolation(t *testing.T) {
	s := newTestStore(t)
	now := time.Now()

	entry := Entry{Filename: "a.txt", UploadedAt: now}
	if _, err := s.PermanentAdd("alice", entry); err != nil {
		t.Fatalf("PermanentAdd: %v", err)
	}

	list, err := s.PermanentList("bob")
	if err != nil {
		t.Fatalf("PermanentList: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("expected bob's index to be untouched, got %+v", list)
	}
}
