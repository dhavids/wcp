package index

import (
	"testing"
	"time"
)

func TestQuotaDefaultsWithoutOverride(t *testing.T) {
	s := newTestStore(t)

	quota, err := s.Quota("alice")
	if err != nil {
		t.Fatalf("Quota: %v", err)
	}
	if quota != DefaultQuota {
		t.Fatalf("expected the default quota, got %d", quota)
	}
}

func TestSetQuotaOverrides(t *testing.T) {
	s := newTestStore(t)

	if err := s.SetQuota("alice", 2<<30); err != nil {
		t.Fatalf("SetQuota: %v", err)
	}
	quota, err := s.Quota("alice")
	if err != nil {
		t.Fatalf("Quota: %v", err)
	}
	if quota != 2<<30 {
		t.Fatalf("expected the overridden quota, got %d", quota)
	}
}

func TestTotalUsageSumsAcrossAllStores(t *testing.T) {
	s := newTestStore(t)
	now := time.Now()
	window := 24 * time.Hour

	if err := s.BufferSet("alice", Entry{Size: 10, UploadedAt: now}); err != nil {
		t.Fatalf("BufferSet: %v", err)
	}
	if _, err := s.PermanentAdd("alice", Entry{Size: 20, UploadedAt: now}); err != nil {
		t.Fatalf("PermanentAdd: %v", err)
	}
	tempEntry := Entry{Size: 30, UploadedAt: now}
	if _, err := s.TempAdd("alice", tempEntry, window, now); err != nil {
		t.Fatalf("TempAdd: %v", err)
	}
	if _, err := s.WebAdd("alice", Entry{Size: 40, UploadedAt: now}, now); err != nil {
		t.Fatalf("WebAdd: %v", err)
	}

	total, err := s.TotalUsage("alice", window, now)
	if err != nil {
		t.Fatalf("TotalUsage: %v", err)
	}
	if total != 100 {
		t.Fatalf("expected 10+20+30+40=100, got %d", total)
	}
}

func TestTotalUsageExcludesExpiredWeb(t *testing.T) {
	s := newTestStore(t)
	now := time.Now()

	if _, err := s.WebAdd("alice", Entry{Size: 40, UploadedAt: now}, now); err != nil {
		t.Fatalf("WebAdd: %v", err)
	}

	total, err := s.TotalUsage("alice", 24*time.Hour, now.Add(25*time.Hour))
	if err != nil {
		t.Fatalf("TotalUsage: %v", err)
	}
	if total != 0 {
		t.Fatalf("expected the expired web entry to no longer count, got %d", total)
	}
}
