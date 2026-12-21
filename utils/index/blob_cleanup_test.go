package index

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// writeFakeBlob creates a throwaway file standing in for a real blob
// (the server normally writes these; index only ever references the
// path), so eviction's os.Remove has something real to delete.
func writeFakeBlob(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatalf("writing fake blob: %v", err)
	}
	return path
}

func TestBufferPushOutDeletesOldBlob(t *testing.T) {
	dir := t.TempDir()
	s := newTestStore(t)

	oldBlob := writeFakeBlob(t, dir, "old.blob")
	oldEntry := Entry{BlobRef: oldBlob, UploadedAt: time.Now()}
	if err := s.BufferSet("alice", oldEntry); err != nil {
		t.Fatalf("BufferSet: %v", err)
	}

	var newBlob string
	for i := range bufferKept {
		newBlob = writeFakeBlob(t, dir, "new"+string(rune('0'+i))+".blob")
		newEntry := Entry{BlobRef: newBlob, UploadedAt: time.Now()}
		if err := s.BufferSet("alice", newEntry); err != nil {
			t.Fatalf("BufferSet: %v", err)
		}
	}

	if _, err := os.Stat(oldBlob); !os.IsNotExist(err) {
		t.Fatalf("expected the old buffer blob to be deleted, stat err=%v", err)
	}
	if _, err := os.Stat(newBlob); err != nil {
		t.Fatalf("expected the new buffer blob to still exist: %v", err)
	}
}

func TestTempEvictionDeletesBlob(t *testing.T) {
	dir := t.TempDir()
	s := newTestStore(t)
	window := 24 * time.Hour // slots = 2
	mon := mustParseDay(t, "2026-01-05")
	wed := mon.Add(48 * time.Hour)

	monBlob := writeFakeBlob(t, dir, "mon.blob")
	entry := Entry{BlobRef: monBlob, UploadedAt: mon}
	if _, err := s.TempAdd("alice", entry, window, mon); err != nil {
		t.Fatalf("TempAdd: %v", err)
	}

	wedBlob := writeFakeBlob(t, dir, "wed.blob")
	wedEntry := Entry{BlobRef: wedBlob, UploadedAt: wed}
	if _, err := s.TempAdd("alice", wedEntry, window, wed); err != nil {
		t.Fatalf("TempAdd: %v", err)
	}

	if _, err := os.Stat(monBlob); !os.IsNotExist(err) {
		t.Fatalf("expected mon's evicted blob to be deleted, stat err=%v", err)
	}
}

func TestWebEvictionDeletesBlob(t *testing.T) {
	dir := t.TempDir()
	s := newTestStore(t)
	now := time.Now()

	blob := writeFakeBlob(t, dir, "web.blob")
	code, err := s.WebAdd("alice", Entry{BlobRef: blob, UploadedAt: now}, now)
	if err != nil {
		t.Fatalf("WebAdd: %v", err)
	}

	if _, _, err := s.WebGet("alice", code, now.Add(25*time.Hour)); err != nil {
		t.Fatalf("WebGet: %v", err)
	}

	if _, err := os.Stat(blob); !os.IsNotExist(err) {
		t.Fatalf("expected the expired web blob to be deleted, stat err=%v", err)
	}
}
