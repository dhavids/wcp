package backend

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRetrieveSuccessAndFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(
		w http.ResponseWriter, r *http.Request,
	) {
		if r.URL.Path == "/missing" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Write([]byte("payload"))
	}))
	defer srv.Close()

	body, _, err := Retrieve(context.Background(), srv.URL+"/ok")
	if err != nil {
		t.Fatalf("Retrieve: %v", err)
	}
	if string(body) != "payload" {
		t.Errorf("Retrieve() = %q, want %q", body, "payload")
	}

	if _, _, err := Retrieve(context.Background(), srv.URL+"/missing"); err == nil {
		t.Fatal("Retrieve should fail on a 404")
	}
}
