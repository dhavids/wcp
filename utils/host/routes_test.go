package host

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRoutesAreRecordedAndServedToSignedInUsers(t *testing.T) {
	a := newTestAPI(t)
	mux := http.NewServeMux()
	a.routes(mux)

	code := runSetRoutes([]string{"-data-dir", a.dataDir,
		"-public", "https://wcp.example.com/", "-tailnet", "https://box.ts.net:8443"})
	if code != 0 {
		t.Fatalf("set routes: exit %d", code)
	}
	runSetRoutes([]string{"-data-dir", a.dataDir, "-tailnet", "none"})

	rec := doRequest(t, mux, httptest.NewRequest(http.MethodGet, "/alice/routes", nil))
	if got := strings.TrimSpace(rec.Body.String()); got !=
		`{"public":"https://wcp.example.com"}` {
		t.Fatalf("routes: status %d: %s", rec.Code, got)
	}
	anon := doAnonymous(t, mux, httptest.NewRequest(http.MethodGet, "/alice/routes", nil))
	if anon.Code == http.StatusOK {
		t.Fatalf("routes without a token: status %d", anon.Code)
	}
	if runSetRoutes([]string{"-data-dir", a.dataDir, "-public", "wcp.example.com"}) == 0 {
		t.Fatal("an address without a scheme was accepted")
	}
}
