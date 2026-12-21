package host

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPostAndInbox(t *testing.T) {
	a := newTestAPI(t)
	if err := a.store.CreateUser("bob"); err != nil {
		t.Fatal(err)
	}
	bobToken, err := a.store.NewToken("bob")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	a.routes(mux)
	call := func(
		method, path, token string, body *bytes.Buffer, ctype string,
	) *httptest.ResponseRecorder {
		t.Helper()
		if body == nil {
			body = &bytes.Buffer{}
		}
		req := httptest.NewRequest(method, path, body)
		req.Header.Set("Authorization", "Bearer "+token)
		if ctype != "" {
			req.Header.Set("Content-Type", ctype)
		}
		return doAnonymous(t, mux, req)
	}

	keys := bytes.NewBufferString(`{"public":"PUB","sealed_private":"PRIV"}`)
	if rec := call("PUT", "/alice/keys", aliceToken, keys, ""); rec.Code != 200 {
		t.Fatalf("set keys: %d %s", rec.Code, rec.Body)
	}
	rec := call("GET", "/alice/keys?as=bob", bobToken, nil, "")
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "PRIV") {
		t.Fatalf("bob reading alice's keys: %d %s", rec.Code, rec.Body)
	}

	body := &bytes.Buffer{}
	mw := multipart.NewWriter(body)
	mw.WriteField("label", "sealed-label")
	fw, _ := mw.CreateFormFile("data", "upload")
	fw.Write([]byte("sealed-body"))
	mw.Close()
	if rec := call("POST", "/alice/inbox?from=bob", aliceToken, body,
		mw.FormDataContentType()); rec.Code != http.StatusUnauthorized {
		t.Fatalf("posting as bob with alice's token: %d", rec.Code)
	}
	body2 := &bytes.Buffer{}
	mw2 := multipart.NewWriter(body2)
	fw2, _ := mw2.CreateFormFile("data", "upload")
	fw2.Write([]byte("sealed-body"))
	mw2.Close()
	rec = call("POST", "/alice/inbox?from=bob", bobToken, body2, mw2.FormDataContentType())
	if rec.Code != 200 || rec.Body.String() != "1" {
		t.Fatalf("post: %d %s", rec.Code, rec.Body)
	}

	var items []map[string]any
	rec = call("GET", "/alice/inbox", aliceToken, nil, "")
	json.Unmarshal(rec.Body.Bytes(), &items)
	if len(items) != 1 || items[0]["from"] != "bob" || items[0]["blob_ref"] != "" {
		t.Fatalf("inbox list: %s", rec.Body)
	}
	rec = call("GET", "/alice/inbox/1", aliceToken, nil, "")
	if rec.Body.String() != "sealed-body" {
		t.Fatalf("inbox get: %d %s", rec.Code, rec.Body)
	}
	rec = call("GET", "/alice/inbox", bobToken, nil, "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("bob listing alice's inbox: %d", rec.Code)
	}
	if rec := call("DELETE", "/alice/inbox/1", aliceToken, nil, ""); rec.Code != 200 {
		t.Fatalf("inbox delete: %d", rec.Code)
	}
}
