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
