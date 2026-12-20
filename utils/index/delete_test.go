package index

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDeleteFreesEachKind(t *testing.T) {
	s := newTestStore(t)
	now := time.Now()
	blob := func(name string) string {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}

	permBlob, tempBlob, webBlob, bufBlob := blob("p"), blob("t"), blob("s"), blob("b")
	perm, _ := s.PermanentAdd("alice", Entry{BlobRef: permBlob, UploadedAt: now})
	temp, _ := s.TempAdd("alice", Entry{BlobRef: tempBlob, UploadedAt: now}, day, now)
	web, _ := s.WebAdd("alice", Entry{BlobRef: webBlob, UploadedAt: now}, now)
	if err := s.BufferSet("alice", Entry{BlobRef: bufBlob}); err != nil {
		t.Fatal(err)
	}

	for _, code := range []string{perm, temp, web, "buffer"} {
		if ok, err := s.Delete("alice", code); !ok || err != nil {
			t.Fatalf("Delete(%s) = %v, %v", code, ok, err)
		}
		if ok, _ := s.Delete("alice", code); ok {
			t.Fatalf("second Delete(%s) found it again", code)
		}
	}
	for _, path := range []string{permBlob, tempBlob, webBlob, bufBlob} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("blob %s was not freed", path)
		}
	}
	if next, _ := s.PermanentAdd("alice", Entry{UploadedAt: now}); next == perm {
		t.Fatalf("deleted %s was handed out again", perm)
	}
}

func TestDeleteOldCapitalCode(t *testing.T) {
	s := newTestStore(t)
	old := permanentData{NextN: 1, Entries: map[string]Entry{"P0": {}}}
	if err := s.saveJSON("alice", permanentFile, &old); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.Delete("alice", "P0"); !ok || err != nil {
		t.Fatalf("Delete(P0) = %v, %v", ok, err)
	}
}
