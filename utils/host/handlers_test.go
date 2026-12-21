package host

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	wcpcode "wcp/utils/code"
	"wcp/utils/index"
)

// aliceToken is the access token newTestAPI issues to "alice".
var aliceToken string

func newTestAPI(t *testing.T) *api {
	t.Helper()
	dir := t.TempDir()
	store, err := index.NewStore(dir)
	if err != nil {
		t.Fatalf("index.NewStore: %v", err)
	}
	if err := store.CreateUser("alice"); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	aliceToken, err = store.NewToken("alice")
	if err != nil {
		t.Fatalf("NewToken: %v", err)
	}
	return &api{store: store, dataDir: dir}
}

// uploadRequest builds a multipart POST /upload request for the given
// mode/filename/content.
func uploadRequest(user, mode, filename, content string) *http.Request {
	body := &bytes.Buffer{}
	w := multipart.NewWriter(body)
	w.WriteField("user", user)
	w.WriteField("mode", mode)
	w.WriteField("filename", filename)
	fw, _ := w.CreateFormFile("data", "upload")
	fw.Write([]byte(content))
	w.Close()

	req := httptest.NewRequest(http.MethodPost, "/upload", body)
	req.Header.Set("Content-Type", w.FormDataContentType())
	return req
}

// doRequest serves req with alice's token attached.
func doRequest(
	t *testing.T, mux *http.ServeMux, req *http.Request,
) *httptest.ResponseRecorder {
	t.Helper()
	req.Header.Set("Authorization", "Bearer "+aliceToken)
	return doAnonymous(t, mux, req)
}

// doAnonymous serves req with whatever headers it already carries.
func doAnonymous(
	t *testing.T, mux *http.ServeMux, req *http.Request,
) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestUploadAndRetrievePermanent(t *testing.T) {
	a := newTestAPI(t)
	mux := http.NewServeMux()
	a.routes(mux)

	rec := doRequest(t, mux, uploadRequest("alice", "permanent", "a.txt", "hello"))
	if rec.Code != http.StatusOK {
		t.Fatalf("upload status %d: %s", rec.Code, rec.Body)
	}
	code := rec.Body.String()
	if code != "p0" {
		t.Fatalf("expected p0, got %q", code)
	}

	rec = doRequest(t, mux, httptest.NewRequest(http.MethodGet, "/alice/"+code, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("retrieve status %d: %s", rec.Code, rec.Body)
	}
	if rec.Body.String() != "hello" {
		t.Fatalf("expected hello, got %q", rec.Body.String())
	}
}

func TestUploadAndRetrieveTemp(t *testing.T) {
	a := newTestAPI(t)
	mux := http.NewServeMux()
	a.routes(mux)

	rec := doRequest(t, mux, uploadRequest("alice", "temp", "", "some text"))
	code := rec.Body.String()
	if _, _, ok := wcpcode.ParseDayCode(code); !ok {
		t.Fatalf("expected a day code, got %q", code)
	}

	rec = doRequest(t, mux, httptest.NewRequest(http.MethodGet, "/alice/"+code, nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "some text" {
		t.Fatalf("retrieve: status %d body %q", rec.Code, rec.Body.String())
	}
}

func TestUploadAndRetrieveBuffer(t *testing.T) {
	a := newTestAPI(t)
	mux := http.NewServeMux()
	a.routes(mux)

	rec := doRequest(t, mux, uploadRequest("alice", "buffer", "", "clipboard contents"))
	if rec.Code != http.StatusOK {
		t.Fatalf("upload status %d: %s", rec.Code, rec.Body)
	}

	rec = doRequest(t, mux, httptest.NewRequest(http.MethodGet, "/alice/buffer", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "clipboard contents" {
		t.Fatalf("buffer retrieve: status %d body %q", rec.Code, rec.Body.String())
	}

	// A second wcpc overwrites the single slot rather than keeping both.
	doRequest(t, mux, uploadRequest("alice", "buffer", "", "newer contents"))
	rec = doRequest(t, mux, httptest.NewRequest(http.MethodGet, "/alice/buffer", nil))
	if rec.Body.String() != "newer contents" {
		t.Fatalf(
			"expected the buffer to have been overwritten, got %q", rec.Body.String(),
		)
	}
}

func TestRetrieveUnknownCode(t *testing.T) {
	a := newTestAPI(t)
	mux := http.NewServeMux()
	a.routes(mux)

	rec := doRequest(t, mux, httptest.NewRequest(http.MethodGet, "/alice/P99", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for an unassigned code, got %d", rec.Code)
	}
}

func TestExistsKnownAndUnknownUser(t *testing.T) {
	a := newTestAPI(t)
	mux := http.NewServeMux()
	a.routes(mux)

	rec := doRequest(t, mux, httptest.NewRequest(http.MethodGet, "/alice/exists", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for a provisioned user, got %d", rec.Code)
	}

	rec = doRequest(t, mux, httptest.NewRequest(http.MethodGet, "/bob/exists", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for an unprovisioned user, got %d", rec.Code)
	}
}

func TestUploadRejectsUnknownUser(t *testing.T) {
	a := newTestAPI(t)
	mux := http.NewServeMux()
	a.routes(mux)

	rec := doRequest(t, mux, uploadRequest("bob", "permanent", "a.txt", "hello"))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for an unprovisioned user, got %d: %s", rec.Code, rec.Body)
	}
}

func TestPrivateRoutesNeedToken(t *testing.T) {
	a := newTestAPI(t)
	mux := http.NewServeMux()
	a.routes(mux)

	rec := doRequest(t, mux, uploadRequest("alice", "permanent", "a.txt", "hello"))
	code := rec.Body.String()
	for _, token := range []string{"", "wrong"} {
		for _, path := range []string{
			"/alice/" + code, "/alice/buffer", "/alice/exists", "/alice/check",
		} {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			if token != "" {
				req.Header.Set("Authorization", "Bearer "+token)
			}
			if rec := doAnonymous(t, mux, req); rec.Code != http.StatusUnauthorized {
				t.Errorf("GET %s with token %q: got %d, want 401", path, token, rec.Code)
			}
		}
		req := uploadRequest("alice", "permanent", "a.txt", "hello")
		if rec := doAnonymous(t, mux, req); rec.Code != http.StatusUnauthorized {
			t.Errorf("upload with token %q: got %d, want 401", token, rec.Code)
		}
	}
}

func TestWebCodeIsPublic(t *testing.T) {
	a := newTestAPI(t)
	mux := http.NewServeMux()
	a.routes(mux)

	rec := doRequest(t, mux, uploadRequest("alice", "web", "a.txt", "shared"))
	code := rec.Body.String()
	req := httptest.NewRequest(http.MethodGet, "/alice/"+code, nil)
	rec = doAnonymous(t, mux, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "shared" {
		t.Fatalf("anonymous GET of %s: got %d %q", code, rec.Code, rec.Body)
	}
}

func TestCheckDefaultListsAllAtOrBelowThreshold(t *testing.T) {
	a := newTestAPI(t)
	mux := http.NewServeMux()
	a.routes(mux)

	for i := 0; i < 5; i++ {
		doRequest(t, mux, uploadRequest("alice", "permanent", "a.txt", "hello"))
	}

	req := httptest.NewRequest(http.MethodGet, "/alice/check?kind=perm", nil)
	rec := doRequest(t, mux, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("check status %d: %s", rec.Code, rec.Body)
	}

	var rows []checkRow
	if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil {
		t.Fatalf("decoding check response: %v", err)
	}
	if len(rows) != 5 {
		t.Fatalf("expected 5 rows, got %d", len(rows))
	}
}

func TestCheckRange(t *testing.T) {
	a := newTestAPI(t)
	mux := http.NewServeMux()
	a.routes(mux)

	for i := 0; i < 5; i++ {
		doRequest(t, mux, uploadRequest("alice", "permanent", "a.txt", "hello"))
	}

	url := "/alice/check?kind=perm&mode=range&from=2&to=3"
	rec := doRequest(t, mux, httptest.NewRequest(http.MethodGet, url, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("check status %d: %s", rec.Code, rec.Body)
	}

	var rows []checkRow
	if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil {
		t.Fatalf("decoding check response: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("expected 2 rows for range 2-3, got %d", len(rows))
	}
}

func TestUploadRejectedOverQuota(t *testing.T) {
	a := newTestAPI(t)
	if err := a.store.SetQuota("alice", 10); err != nil {
		t.Fatalf("SetQuota: %v", err)
	}
	mux := http.NewServeMux()
	a.routes(mux)

	req := uploadRequest("alice", "permanent", "a.txt", "0123456789ABCDEF")
	rec := doRequest(t, mux, req)
	if rec.Code != http.StatusInsufficientStorage {
		t.Fatalf("expected 507 over quota, got %d: %s", rec.Code, rec.Body)
	}
	if !contains(rec.Body.String(), "out of space") {
		t.Fatalf("expected an 'out of space' message, got %q", rec.Body.String())
	}
}

func TestUploadAllowedUnderQuota(t *testing.T) {
	a := newTestAPI(t)
	if err := a.store.SetQuota("alice", 1000); err != nil {
		t.Fatalf("SetQuota: %v", err)
	}
	mux := http.NewServeMux()
	a.routes(mux)

	rec := doRequest(t, mux, uploadRequest("alice", "permanent", "a.txt", "hello"))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected the upload to fit under quota, got %d: %s", rec.Code, rec.Body)
	}
}

// TestQuotaCountsAcrossUploadModes confirms a temp upload filling the
// quota blocks a later upload under a different mode too — usage is
// tracked per user across all four stores, not per store. (Eviction
// actually freeing the space back up is covered at the index-package
// level, in blob_cleanup_test.go — exercising it here would need
// manipulating the clock across calendar days inside an HTTP test.)
func TestQuotaCountsAcrossUploadModes(t *testing.T) {
	a := newTestAPI(t)
	if err := a.store.SetQuota("alice", 10); err != nil {
		t.Fatalf("SetQuota: %v", err)
	}
	mux := http.NewServeMux()
	a.routes(mux)

	rec := doRequest(t, mux, uploadRequest("alice", "temp", "", "0123456789"))
	if rec.Code != http.StatusOK {
		t.Fatalf("first upload: status %d: %s", rec.Code, rec.Body)
	}

	rec = doRequest(t, mux, uploadRequest("alice", "permanent", "", "x"))
	if rec.Code != http.StatusInsufficientStorage {
		t.Fatalf("expected the second upload to be rejected, got %d", rec.Code)
	}
}

func TestDeleteRemovesCode(t *testing.T) {
	a := newTestAPI(t)
	mux := http.NewServeMux()
	a.routes(mux)

	code := doRequest(t, mux, uploadRequest("alice", "permanent", "", "keep")).Body.String()
	del := func(token string) int {
		req := httptest.NewRequest(http.MethodDelete, "/alice/"+code, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		return doAnonymous(t, mux, req).Code
	}

	if got := del("wrong"); got != http.StatusUnauthorized {
		t.Fatalf("delete with a bad token: status %d", got)
	}
	if got := del(aliceToken); got != http.StatusOK {
		t.Fatalf("delete: status %d", got)
	}
	if got := del(aliceToken); got != http.StatusNotFound {
		t.Fatalf("second delete: status %d", got)
	}
}

func TestUploadRefusedWithoutAValidToken(t *testing.T) {
	a := newTestAPI(t)
	mux := http.NewServeMux()
	a.routes(mux)

	req := uploadRequest("alice", "temp", "", "no token")
	if rec := doAnonymous(t, mux, req); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token: status %d, want 401", rec.Code)
	}
	req = uploadRequest("alice", "temp", "", "wrong token")
	req.Header.Set("Authorization", "Bearer not-a-token")
	if rec := doAnonymous(t, mux, req); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token: status %d, want 401", rec.Code)
	}
}

func TestUploadRefusedForAnotherUser(t *testing.T) {
	a := newTestAPI(t)
	if err := a.store.CreateUser("bobby"); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	mux := http.NewServeMux()
	a.routes(mux)

	rec := doRequest(t, mux, uploadRequest("bobby", "temp", "", "into bobby's"))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("alice's token for bobby: status %d, want 401", rec.Code)
	}
}

func TestUploadLinkTakesOneUpload(t *testing.T) {
	a := newTestAPI(t)
	mux := http.NewServeMux()
	a.routes(mux)

	add := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/alice/requests",
			strings.NewReader(`{"note":"the invoice"}`))
		return doRequest(t, mux, req)
	}
	if rec := add(); rec.Code != http.StatusConflict {
		t.Fatalf("link without inbox keys: status %d, want 409", rec.Code)
	}
	keys := index.Keys{Public: "pub", SealedPrivate: "priv"}
	if err := a.store.KeysSet("alice", keys); err != nil {
		t.Fatalf("KeysSet: %v", err)
	}
	rec := add()
	var link index.UploadRequest
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &link) != nil {
		t.Fatalf("make link: status %d: %s", rec.Code, rec.Body)
	}

	info := doAnonymous(t, mux, httptest.NewRequest(http.MethodGet,
		"/alice/requests/"+link.Code, nil))
	if info.Code != http.StatusOK || !strings.Contains(info.Body.String(), "the invoice") {
		t.Fatalf("link info: status %d: %s", info.Code, info.Body)
	}

	send := func() int {
		req := uploadRequest("", "", "", "sealed bytes")
		req.URL.Path = "/alice/requests/" + link.Code
		return doAnonymous(t, mux, req).Code
	}
	if code := send(); code != http.StatusOK {
		t.Fatalf("first upload: status %d", code)
	}
	if code := send(); code != http.StatusNotFound {
		t.Fatalf("second upload: status %d, want 404", code)
	}
	items, err := a.store.InboxList("alice", time.Now())
	if err != nil || len(items) != 1 || items[0].From != "link "+link.Code {
		t.Fatalf("inbox after upload: %+v, %v", items, err)
	}
}

func TestOnceShareServesOneDownload(t *testing.T) {
	a := newTestAPI(t)
	mux := http.NewServeMux()
	a.routes(mux)

	rec := doRequest(t, mux, uploadRequest("alice", "once", "", "secret bytes"))
	if rec.Code != http.StatusOK {
		t.Fatalf("upload: status %d: %s", rec.Code, rec.Body)
	}
	share := strings.TrimSpace(rec.Body.String())
	entry, _, _ := a.store.WebGet("alice", share, time.Now())

	fetch := func() *httptest.ResponseRecorder {
		return doAnonymous(t, mux, httptest.NewRequest(http.MethodGet, "/alice/"+share, nil))
	}
	if got := fetch(); got.Code != http.StatusOK || got.Body.String() != "secret bytes" {
		t.Fatalf("first fetch: status %d: %q", got.Code, got.Body)
	}
	if got := fetch(); got.Code != http.StatusGone {
		t.Fatalf("second fetch: status %d, want 410", got.Code)
	}
	if _, err := os.Stat(entry.BlobRef); !os.IsNotExist(err) {
		t.Fatalf("expected the blob to be gone, stat err=%v", err)
	}
}
