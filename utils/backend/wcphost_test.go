package backend

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// mockWcpHost stands in for server/handlers.go's real routes — just
// enough of their shape for the client-side functions to exercise
// against, without importing the (unimportable, package main)
// server itself.
func mockWcpHost(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()

	mux.HandleFunc("POST /upload", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatalf("ParseMultipartForm: %v", err)
		}
		if r.FormValue("user") != "alice" {
			t.Errorf("user field = %q, want alice", r.FormValue("user"))
		}
		if got := r.Header.Get("Authorization"); got != "Bearer tok" {
			t.Errorf("Authorization = %q, want Bearer tok", got)
		}
		file, _, err := r.FormFile("data")
		if err != nil {
			t.Fatalf("FormFile: %v", err)
		}
		defer file.Close()
		fmt.Fprint(w, "p0")
	})
	mux.HandleFunc("GET /{user}/exists", func(w http.ResponseWriter, r *http.Request) {
		authed := r.Header.Get("Authorization") == "Bearer tok"
		if r.PathValue("user") != "alice" || !authed {
			http.Error(w, "unknown user or bad token", http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /{user}/buffer", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "buffered text")
	})
	mux.HandleFunc("GET /{user}/check", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(
			w, `[{"code":"p0","filename":"a.txt","uploaded_at":"2026-01-01T00:00:00Z"}]`,
		)
	})
	mux.HandleFunc("GET /{user}/{code}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("code") != "p0" {
			http.Error(w, "no such code", http.StatusNotFound)
			return
		}
		fmt.Fprint(w, "hello")
	})

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestUploadWcpHost(t *testing.T) {
	srv := mockWcpHost(t)

	reader := strings.NewReader("hello")
	code, err := UploadWcpHost(
		context.Background(), srv.URL, "alice", "tok", "permanent", "a.txt", "",
		reader,
	)
	if err != nil {
		t.Fatalf("UploadWcpHost: %v", err)
	}
	if code != "p0" {
		t.Errorf("UploadWcpHost() = %q, want P0", code)
	}
}

func TestRetrieveWcpHost(t *testing.T) {
	srv := mockWcpHost(t)

	body, err := RetrieveWcpHost(context.Background(), srv.URL, "alice", "tok", "p0")
	if err != nil {
		t.Fatalf("RetrieveWcpHost: %v", err)
	}
	if string(body) != "hello" {
		t.Errorf("RetrieveWcpHost() = %q, want hello", body)
	}

	_, err = RetrieveWcpHost(context.Background(), srv.URL, "alice", "", "P99")
	if err == nil {
		t.Error("expected an error for an unassigned code")
	}
}

func TestRetrieveWcpHostBuffer(t *testing.T) {
	srv := mockWcpHost(t)

	body, err := RetrieveWcpHostBuffer(context.Background(), srv.URL, "alice", "tok")
	if err != nil {
		t.Fatalf("RetrieveWcpHostBuffer: %v", err)
	}
	if string(body) != "buffered text" {
		t.Errorf("RetrieveWcpHostBuffer() = %q, want %q", body, "buffered text")
	}
}

func TestWcpHostUserExists(t *testing.T) {
	srv := mockWcpHost(t)

	ok, err := WcpHostUserExists(context.Background(), srv.URL, "alice", "tok")
	if err != nil {
		t.Fatalf("WcpHostUserExists: %v", err)
	}
	if !ok {
		t.Error("expected alice to exist")
	}

	ok, err = WcpHostUserExists(context.Background(), srv.URL, "bob", "tok")
	if err != nil {
		t.Fatalf("WcpHostUserExists: %v", err)
	}
	if ok {
		t.Error("expected bob not to exist")
	}

	ok, err = WcpHostUserExists(context.Background(), srv.URL, "alice", "wrong")
	if err != nil {
		t.Fatalf("WcpHostUserExists: %v", err)
	}
	if ok {
		t.Error("expected a wrong token to be rejected")
	}
}

func TestCheckWcpHost(t *testing.T) {
	srv := mockWcpHost(t)

	rows, _, err := CheckWcpHost(
		context.Background(), srv.URL, "alice", "tok", "perm", "default", 0, 0,
	)
	if err != nil {
		t.Fatalf("CheckWcpHost: %v", err)
	}
	if len(rows) != 1 || rows[0].Code != "p0" || rows[0].Filename != "a.txt" {
		t.Errorf("CheckWcpHost() = %+v, unexpected", rows)
	}
}

func TestCheckWcpHostParsesEmptyList(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{user}/check", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode([]WcpHostCheckRow{}); err != nil {
			t.Fatalf("encoding: %v", err)
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	rows, _, err := CheckWcpHost(
		context.Background(), srv.URL, "alice", "tok", "temp", "all", 0, 0,
	)
	if err != nil {
		t.Fatalf("CheckWcpHost: %v", err)
	}
	if len(rows) != 0 {
		t.Errorf("expected no rows, got %+v", rows)
	}
}
