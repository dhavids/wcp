package index

import (
	"testing"
	"time"
)

func TestBufferGetEmpty(t *testing.T) {
	s := newTestStore(t)

	_, ok, err := s.BufferGet("alice")
	if err != nil {
		t.Fatalf("BufferGet: %v", err)
	}
	if ok {
		t.Fatal("expected no buffer entry yet")
	}
}

func TestBufferSetOverwrites(t *testing.T) {
	s := newTestStore(t)
	now := time.Now()

	first := Entry{Filename: "a.txt", BlobRef: "blob-a", UploadedAt: now}
	if err := s.BufferSet("alice", first); err != nil {
		t.Fatalf("BufferSet: %v", err)
	}

	second := Entry{Filename: "b.txt", BlobRef: "blob-b", UploadedAt: now}
	if err := s.BufferSet("alice", second); err != nil {
		t.Fatalf("BufferSet: %v", err)
	}

	got, ok, err := s.BufferGet("alice")
	if err != nil {
		t.Fatalf("BufferGet: %v", err)
	}
	if !ok {
		t.Fatal("expected a buffer entry")
	}
	if got.Filename != "b.txt" {
		t.Fatalf("expected the second set to win, got %q", got.Filename)
	}
}

func TestBufferKeepsTheLastFivePushes(t *testing.T) {
	s := newTestStore(t)
	now := time.Now()

	for i := range 6 {
		e := Entry{Filename: string(rune('a' + i)), UploadedAt: now}
		if err := s.BufferSet("alice", e); err != nil {
			t.Fatalf("BufferSet: %v", err)
		}
	}
	list, err := s.BufferList("alice", time.Hour, now)
	if err != nil {
		t.Fatalf("BufferList: %v", err)
	}
	var got string
	for _, ce := range list {
		got += ce.Code + "=" + ce.Entry.Filename + " "
	}
	if want := "buffer=f b2=e b3=d b4=c b5=b "; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	// Dropping the newest makes the next one the buffer
	if ok, err := s.Delete("alice", "buffer"); !ok || err != nil {
		t.Fatalf("Delete buffer: %v %v", ok, err)
	}
	if e, _, _ := s.BufferGet("alice"); e.Filename != "e" {
		t.Fatalf("after delete the buffer is %q, want e", e.Filename)
	}
	if ok, err := s.Delete("alice", "b3"); !ok || err != nil {
		t.Fatalf("Delete b3: %v %v", ok, err)
	}
	if e, ok, _ := s.BufferAt("alice", "b3", time.Hour, now); !ok || e.Filename != "b" {
		t.Fatalf("after deleting b3, b3 is %q, want b", e.Filename)
	}
}

func TestBufferHistoryExpires(t *testing.T) {
	s := newTestStore(t)
	now := time.Now()

	old := Entry{Filename: "old", UploadedAt: now.Add(-48 * time.Hour)}
	if err := s.BufferSet("alice", old); err != nil {
		t.Fatalf("BufferSet: %v", err)
	}
	if err := s.BufferSet("alice", Entry{Filename: "new", UploadedAt: now}); err != nil {
		t.Fatalf("BufferSet: %v", err)
	}
	list, err := s.BufferList("alice", 24*time.Hour, now)
	if err != nil {
		t.Fatalf("BufferList: %v", err)
	}
	if len(list) != 1 || list[0].Entry.Filename != "new" {
		t.Fatalf("expected only the new push, got %+v", list)
	}
}
