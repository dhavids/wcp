package host

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	wcpcode "wcp/utils/code"
	"wcp/utils/config"
	"wcp/utils/index"
	"wcp/utils/rtlog"
)

// formSlack is how much of an upload request can be form fields and
// a label rather than the file itself.
const formSlack = 64 << 10

// maxUploadBytes is wcp-host's per-upload cap (750MB).
const maxUploadBytes = 750 << 20

// maxLabelBytes caps an upload's encrypted label: a name or a short
// text preview.
const maxLabelBytes = 4 << 10

// maxInviteBytes caps an encrypted join bundle, which holds a few short
// strings.
const maxInviteBytes = 64 << 10

// inboxHeader carries a signed-in user's inbox summary on each reply.
const inboxHeader = "X-Wcp-Inbox"

// api wires the index.Store and the data directory the handlers need
// to reach blob storage and server-wide config alongside it.
type api struct {
	store   *index.Store
	dataDir string
	guesses guessLimiter
	log     *rtlog.ServerLog
	debug   debugState
}

// checkRow is one line of a `wcp check` listing.
type checkRow struct {
	Code       string    `json:"code"`
	Filename   string    `json:"filename"`
	Label      string    `json:"label,omitempty"`
	Size       int64     `json:"size"`
	UploadedAt time.Time `json:"uploaded_at"`
}

// Public functions

// routes registers every handler on mux.
func (a *api) routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /upload", a.handleUpload)
	mux.HandleFunc("GET /{user}/exists", a.handleExists)
	mux.HandleFunc("GET /{user}/buffer", a.handleBuffer)
	mux.HandleFunc("GET /{user}/check", a.handleCheck)
	mux.HandleFunc("POST /{user}/invite", a.handleInvite)
	mux.HandleFunc("GET /{user}/join/{code}", a.handleJoin)
	a.browserRoutes(mux)
	a.inboxRoutes(mux)
	a.requestRoutes(mux)
	a.routesRoutes(mux)
	a.webRoutes(mux)
	mux.HandleFunc("GET /{user}/{code}", a.handleRetrieve)
	mux.HandleFunc("DELETE /{user}/{code}", a.handleDelete)
}

// Helpers

// handleUpload stores an upload under the mode its "mode" field
// names (buffer/permanent/temp), returning the assigned code as the
// plain-text body and nothing else.
func (a *api) handleUpload(w http.ResponseWriter, r *http.Request) {
	// The user is a form field, so find the token's owner first: an
	// upload with no valid token is refused before its body is read
	owner, ok := a.store.TokenOwner(bearerToken(r))
	if !ok {
		a.missed(r)
		http.Error(w, "server: unknown user or bad token", http.StatusUnauthorized)
		return
	}
	a.noteInbox(w, owner)
	// The form around the file (fields, a label) is under formSlack;
	// the exact check on the file's own size follows below
	if r.ContentLength > formSlack {
		if err := a.checkQuota(owner, r.ContentLength-formSlack); err != nil {
			http.Error(w, err.Error(), http.StatusInsufficientStorage)
			return
		}
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			http.Error(w, "server: upload too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "server: parsing upload: "+err.Error(), http.StatusBadRequest)
		return
	}
	defer r.MultipartForm.RemoveAll()

	user := r.FormValue("user")
	if err := config.ValidateUsername(user); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if user != owner {
		a.missed(r)
		http.Error(w, "server: unknown user or bad token", http.StatusUnauthorized)
		return
	}

	file, header, err := r.FormFile("data")
	if err != nil {
		http.Error(w, "server: missing upload data", http.StatusBadRequest)
		return
	}
	defer file.Close()

	if err := a.checkQuota(user, header.Size); err != nil {
		http.Error(w, err.Error(), http.StatusInsufficientStorage)
		return
	}

	blobRef, err := saveBlob(a.dataDir, user, file)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	label := r.FormValue("label")
	if len(label) > maxLabelBytes {
		http.Error(w, "server: upload label too long", http.StatusBadRequest)
		return
	}
	entry := index.Entry{
		Filename:   r.FormValue("filename"),
		Label:      label,
		BlobRef:    blobRef,
		UploadedAt: time.Now(),
		Size:       header.Size,
	}

	mode := r.FormValue("mode")
	code, err := a.addEntry(user, mode, entry)
	if err != nil {
		http.Error(w, err.Error(), httpStatus(err))
		return
	}
	a.logUpload(r, user, mode, code, header.Size)
	fmt.Fprint(w, code)
}

// checkQuota rejects an upload that would push user over their total
// storage cap (DefaultQuota unless `server --set-quota` overrode it)
// — "out of space", not a partial/best-effort warning. There's no
// user-facing way to free space early; a temp/web entry's blob frees
// itself on its own natural eviction (see utils/index's removeBlob),
// and anything else needs an admin action, not a client-side delete.
func (a *api) checkQuota(user string, incoming int64) error {
	window, err := readRetention(a.dataDir)
	if err != nil {
		return err
	}
	used, err := a.store.TotalUsage(user, window, time.Now())
	if err != nil {
		return err
	}
	quota, err := a.store.Quota(user)
	if err != nil {
		return err
	}
	if used+incoming > quota {
		return fmt.Errorf("server: out of space")
	}
	return nil
}

// addEntry stores entry under the mode its upload request named,
// returning the assigned code ("buffer" has none, so it echoes the
// mode itself).
func (a *api) addEntry(user, mode string, entry index.Entry) (string, error) {
	switch mode {
	case "buffer":
		if err := a.store.BufferSet(user, entry); err != nil {
			return "", err
		}
		return "buffer", nil
	case "permanent":
		return a.store.PermanentAdd(user, entry)
	case "", "temp":
		window, err := readRetention(a.dataDir)
		if err != nil {
			return "", err
		}
		return a.store.TempAdd(user, entry, window, time.Now())
	case "web":
		return a.store.WebAdd(user, entry, time.Now())
	case "once":
		entry.Once = true
		return a.store.WebAdd(user, entry, time.Now())
	default:
		return "", fmt.Errorf("server: unknown mode %q", mode)
	}
}

// handleInvite stores the request body (an encrypted join bundle) as
// the user's one live invite and replies with its join code. An
// "expires" query in seconds asks for a longer life; the reply's
// Wcp-Expires header says how long it got, in seconds.
func (a *api) handleInvite(w http.ResponseWriter, r *http.Request) {
	user := r.PathValue("user")
	if !a.authorized(w, r, user) {
		return
	}
	bundle, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxInviteBytes))
	if err != nil {
		http.Error(w, "server: invite too large", http.StatusRequestEntityTooLarge)
		return
	}
	secs, _ := strconv.ParseInt(r.URL.Query().Get("expires"), 10, 64)
	now := time.Now()
	code, expires, err := a.store.InviteSet(
		user, bundle, time.Duration(secs)*time.Second, now,
	)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Wcp-Expires", strconv.Itoa(int(expires.Sub(now).Seconds())))
	w.Write([]byte(code))
}

// handleJoin hands out a join bundle once. It needs no token: the
// joining device has none yet, and the bundle is encrypted with a key
// only the join line carries.
func (a *api) handleJoin(w http.ResponseWriter, r *http.Request) {
	user, code := r.PathValue("user"), r.PathValue("code")
	bundle, ok, err := a.store.InviteTake(user, code, time.Now())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if !ok {
		a.missed(r)
		http.Error(w, "server: no such join code", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write(bundle)
}

// handleExists backs `wcp set user`'s round-trip check: 200 when the
// user exists and the request carries their token, 401 otherwise.
func (a *api) handleExists(w http.ResponseWriter, r *http.Request) {
	if !a.authorized(w, r, r.PathValue("user")) {
		return
	}
	w.WriteHeader(http.StatusOK)
}

// handleBuffer serves user's single buffer slot — `wcpp`/`wcpv`'s
// no-code retrieval.
func (a *api) handleBuffer(w http.ResponseWriter, r *http.Request) {
	user := r.PathValue("user")
	if !a.authorized(w, r, user) {
		return
	}
	entry, ok, err := a.store.BufferGet(user)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if !ok {
		http.Error(w, "server: buffer is empty", http.StatusNotFound)
		return
	}
	a.writeBlob(w, entry)
}

// handleRetrieve serves a permanent or temporary upload by its full
// code — a flat lookup, dispatched on the code's leading letter, with
// no slot-math re-derivation for a "T" code. Only "S" (share) codes
// are public; the rest need the owner's token.
func (a *api) handleRetrieve(w http.ResponseWriter, r *http.Request) {
	if wantsPage(r) {
		servePage(w, r)
		return
	}
	user, code := r.PathValue("user"), r.PathValue("code")
	if !strings.HasPrefix(code, "s") && !a.authorized(w, r, user) {
		return
	}

	entry, ok, err := a.lookup(user, code)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if !ok {
		a.missed(r)
		http.Error(w, "server: no such code", http.StatusNotFound)
		return
	}
	if entry.Once && entry.BlobRef == "" {
		http.Error(w, "server: this link was already opened", http.StatusGone)
		return
	}
	if entry.Once {
		w.Header().Set("X-Wcp-Once", "1")
		defer os.Remove(entry.BlobRef)
	}
	a.writeBlob(w, entry)
}

// handleCheck lists a user's permanent or temporary index, selecting
// the default condensed view, the full listing, or a specific range —
// backing `wcp check`/`check all`/`check range`.
func (a *api) handleCheck(w http.ResponseWriter, r *http.Request) {
	user := r.PathValue("user")
	if !a.authorized(w, r, user) {
		return
	}
	q := r.URL.Query()

	list, err := a.listFor(user, q.Get("kind"))
	if err != nil {
		http.Error(w, err.Error(), httpStatus(err))
		return
	}

	switch mode := q.Get("mode"); mode {
	case "", "default":
		list = index.SelectDefault(list)
	case "all":
		// Already the full list.
	case "range":
		list, err = selectRangeFromQuery(list, q.Get("from"), q.Get("to"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	default:
		http.Error(w, "server: unknown check mode "+mode, http.StatusBadRequest)
		return
	}

	window, err := readRetention(a.dataDir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	day, err := a.store.TempDay(time.Now())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Wcp-Day", strconv.Itoa(day))
	w.Header().Set("Wcp-Retention-Days", strconv.Itoa(index.RetentionDays(window)))
	writeCheckList(w, list)
}

// writeCheckList replies with list as a JSON array, one row per
// entry — structured rather than delimited text, since a filename can
// contain almost anything.
func writeCheckList(w http.ResponseWriter, list []index.CodeEntry) {
	rows := make([]checkRow, len(list))
	for i, e := range list {
		rows[i] = checkRow{
			Code:       e.Code,
			Filename:   e.Entry.Filename,
			Label:      e.Entry.Label,
			Size:       e.Entry.Size,
			UploadedAt: e.Entry.UploadedAt,
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(rows)
}

// authorized reports whether r carries user's token as
// "Authorization: Bearer <token>", replying 401 when it doesn't.
func (a *api) authorized(w http.ResponseWriter, r *http.Request, user string) bool {
	if a.store.CheckToken(user, bearerToken(r)) {
		a.noteInbox(w, user)
		return true
	}
	a.missed(r)
	http.Error(w, "server: unknown user or bad token", http.StatusUnauthorized)
	return false
}

// noteInbox tells a signed-in device what user's inbox holds, as
// "X-Wcp-Inbox: <items> <newest number>", so it can mention new items
// without asking separately.
func (a *api) noteInbox(w http.ResponseWriter, user string) {
	count, newest, err := a.store.InboxSummary(user, time.Now())
	if err != nil {
		return
	}
	w.Header().Set(inboxHeader, fmt.Sprintf("%d %d", count, newest))
}

// bearerToken returns the request's access token, "" when it has none.
func bearerToken(r *http.Request) string {
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return token
}

func (a *api) writeBlob(w http.ResponseWriter, entry index.Entry) {
	data, err := readBlob(entry.BlobRef)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	noReuse(w)
	w.Write(data)
}

// handleDelete removes one of the user's own entries — a temp,
// permanent or share code, or the buffer — and frees its space.
func (a *api) handleDelete(w http.ResponseWriter, r *http.Request) {
	user, code := r.PathValue("user"), strings.ToLower(r.PathValue("code"))
	if !a.authorized(w, r, user) {
		return
	}

	ok, err := a.store.Delete(user, code)
	if err == nil && !ok && code != "buffer" {
		// Codes issued before codes were lowercase start with a capital
		ok, err = a.store.Delete(user, strings.ToUpper(code[:1])+code[1:])
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if !ok {
		http.Error(w, "server: no such code", http.StatusNotFound)
		return
	}
	a.log.Event("delete", map[string]any{"ip": clientIP(r), "user": user, "code": code})
	fmt.Fprint(w, "deleted")
}

// lookup resolves code against whichever store its leading letter
// names. Codes issued before codes were lowercase start with a capital,
// so a miss is retried that way.
func (a *api) lookup(user, code string) (index.Entry, bool, error) {
	entry, ok, err := a.lookupExact(user, code)
	if ok || err != nil || code == "" {
		return entry, ok, err
	}
	return a.lookupExact(user, strings.ToUpper(code[:1])+code[1:])
}

func (a *api) lookupExact(user, code string) (index.Entry, bool, error) {
	switch strings.ToLower(code[:min(len(code), 1)]) {
	case "p":
		return a.store.PermanentGet(user, code)
	case "s":
		return a.store.WebTake(user, code, time.Now())
	case "b":
		window, err := readRetention(a.dataDir)
		if err != nil {
			return index.Entry{}, false, err
		}
		return a.store.BufferAt(user, code, window, time.Now())
	}
	// Everything else a server issues is a temp code: a5, aa5, or t5
	if !wcpcode.IsWcpHostCode(code) {
		return index.Entry{}, false, nil
	}
	window, err := readRetention(a.dataDir)
	if err != nil {
		return index.Entry{}, false, err
	}
	return a.store.TempGet(user, code, window, time.Now())
}

func (a *api) listFor(user, kind string) ([]index.CodeEntry, error) {
	switch kind {
	case "buffer":
		window, err := readRetention(a.dataDir)
		if err != nil {
			return nil, err
		}
		return a.store.BufferList(user, window, time.Now())
	case "perm":
		return a.store.PermanentList(user)
	case "", "temp":
		window, err := readRetention(a.dataDir)
		if err != nil {
			return nil, err
		}
		return a.store.TempList(user, window, time.Now())
	default:
		return nil, fmt.Errorf("server: unknown check kind %q", kind)
	}
}

func selectRangeFromQuery(
	list []index.CodeEntry, fromStr, toStr string,
) ([]index.CodeEntry, error) {
	from, err := strconv.Atoi(fromStr)
	if err != nil {
		return nil, fmt.Errorf("server: invalid 'from' value %q", fromStr)
	}
	to, err := strconv.Atoi(toStr)
	if err != nil {
		return nil, fmt.Errorf("server: invalid 'to' value %q", toStr)
	}
	return index.SelectRange(list, from, to)
}

// httpStatus maps a handler error to a status code — everything not
// specifically recognized is a 500, since the index/blob layers only
// return errors for unexpected I/O failures, not expected misses
// (those are plain ok=false, not an error).
func httpStatus(err error) int {
	msg := err.Error()
	badInput := strings.Contains(msg, "unknown mode") ||
		strings.Contains(msg, "unknown check kind")
	if badInput {
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}
