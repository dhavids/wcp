package host

import (
	"encoding/json"
	"net/http"
	"time"
	"unicode/utf8"
)

// browserRequest is the JSON body of the browser sign-in routes.
type browserRequest struct {
	Browser string `json:"browser"`
	Pin     string `json:"pin"`
}

// browserReply carries a browser's id and secret, or the PIN tries left.
type browserReply struct {
	Browser string `json:"browser,omitempty"`
	Secret  string `json:"secret,omitempty"`
	Left    int    `json:"left,omitempty"`
}

// Helpers

func (a *api) browserRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /{user}/browser", a.handleBrowserAdd)
	mux.HandleFunc("POST /{user}/browser/unlock", a.handleBrowserUnlock)
	mux.HandleFunc("POST /{user}/browser/forget", a.handleBrowserForget)
}

// handleBrowserAdd signs a browser in under a new PIN and replies with
// its id and secret.
func (a *api) handleBrowserAdd(w http.ResponseWriter, r *http.Request) {
	user := r.PathValue("user")
	if !a.authorized(w, r, user) {
		return
	}
	req, ok := readBrowserRequest(w, r)
	if !ok {
		return
	}
	if n := utf8.RuneCountInString(req.Pin); n < 4 || n > 64 {
		http.Error(w, "server: a PIN is 4 to 64 characters", http.StatusBadRequest)
		return
	}
	id, secret, err := a.store.BrowserAdd(user, req.Pin, time.Now())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, browserReply{Browser: id, Secret: secret})
}

// handleBrowserUnlock replies with a browser's secret when the PIN is
// right, 403 with the tries left when it is wrong, and 404 once the
// browser is signed out. It needs no token.
func (a *api) handleBrowserUnlock(w http.ResponseWriter, r *http.Request) {
	req, ok := readBrowserRequest(w, r)
	if !ok {
		return
	}
	secret, left, known, err := a.store.BrowserUnlock(
		r.PathValue("user"), req.Browser, req.Pin, time.Now(),
	)
	if err == nil && secret == "" {
		a.missed(r)
	}
	switch {
	case err != nil:
		http.Error(w, err.Error(), http.StatusInternalServerError)
	case !known:
		http.Error(w, "server: this browser is not signed in", http.StatusNotFound)
	case secret == "" && left == 0:
		http.Error(w, "server: too many wrong PINs", http.StatusNotFound)
	case secret == "":
		writeJSON(w, http.StatusForbidden, browserReply{Left: left})
	default:
		writeJSON(w, http.StatusOK, browserReply{Secret: secret})
	}
}

// handleBrowserForget signs a browser out.
func (a *api) handleBrowserForget(w http.ResponseWriter, r *http.Request) {
	user := r.PathValue("user")
	if !a.authorized(w, r, user) {
		return
	}
	req, ok := readBrowserRequest(w, r)
	if !ok {
		return
	}
	if err := a.store.BrowserRemove(user, req.Browser); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func readBrowserRequest(w http.ResponseWriter, r *http.Request) (browserRequest, bool) {
	var req browserRequest
	body := http.MaxBytesReader(w, r.Body, 4<<10)
	if err := json.NewDecoder(body).Decode(&req); err != nil {
		http.Error(w, "server: bad request body", http.StatusBadRequest)
		return req, false
	}
	return req, true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
