package host

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"wcp/utils/index"
)

const (
	// maxRequestNote caps an upload link's note, shown to the sender.
	maxRequestNote = 300
	// maxRequestLife is the longest an upload link can stay open.
	maxRequestLife = 30 * 24 * time.Hour
	// defaultRequestLife is how long a link stays open unless asked.
	defaultRequestLife = 24 * time.Hour
	// maxRequestBody caps the settings a link is made with.
	maxRequestBody = 4 << 10
)

// errLinkClosed is what a sender sees for any link that can't take an
// upload, so a guess learns nothing about which links exist.
const errLinkClosed = "server: this upload link was already used or has expired"

// requestSettings is what `wcp request` and the page send to make a
// link.
type requestSettings struct {
	Note        string `json:"note"`
	MaxBytes    int64  `json:"max_bytes"`
	ExpiresSecs int64  `json:"expires_secs"`
}

// requestInfo is what a sender's page needs: the note, the limits and
// the user's inbox key to seal the file to.
type requestInfo struct {
	Note     string    `json:"note,omitempty"`
	MaxBytes int64     `json:"max_bytes"`
	Expires  time.Time `json:"expires"`
	Public   string    `json:"public"`
}

// requestRoutes registers the upload link handlers on mux.
func (a *api) requestRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /{user}/requests", a.handleRequestAdd)
	mux.HandleFunc("GET /{user}/requests", a.handleRequestList)
	mux.HandleFunc("DELETE /{user}/requests/{code}", a.handleRequestDelete)
	mux.HandleFunc("GET /{user}/requests/{code}", a.handleRequestInfo)
	mux.HandleFunc("POST /{user}/requests/{code}", a.handleRequestUpload)
}

// handleRequestAdd makes an upload link for the signed-in user. The
// user needs inbox keys first, since uploads are sealed to them.
func (a *api) handleRequestAdd(w http.ResponseWriter, r *http.Request) {
	user := r.PathValue("user")
	if !a.authorized(w, r, user) {
		return
	}
	if _, ok, err := a.store.KeysGet(user); err != nil || !ok {
		http.Error(w, "server: set up your inbox first (wcp list inbox)", http.StatusConflict)
		return
	}
	var set requestSettings
	body := http.MaxBytesReader(w, r.Body, maxRequestBody)
	if err := json.NewDecoder(body).Decode(&set); err != nil {
		http.Error(w, "server: bad upload link settings", http.StatusBadRequest)
		return
	}
	if len(set.Note) > maxRequestNote {
		http.Error(w, "server: the note is too long", http.StatusBadRequest)
		return
	}
	life := time.Duration(set.ExpiresSecs) * time.Second
	if life <= 0 {
		life = defaultRequestLife
	}
	maxBytes := set.MaxBytes
	if maxBytes <= 0 || maxBytes > maxUploadBytes {
		maxBytes = maxUploadBytes
	}
	now := time.Now()
	link, err := a.store.RequestAdd(user, index.UploadRequest{
		Note: set.Note, MaxBytes: maxBytes, Expires: now.Add(min(life, maxRequestLife)),
	}, now)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, link)
}

// handleRequestList replies with the signed-in user's upload links.
func (a *api) handleRequestList(w http.ResponseWriter, r *http.Request) {
	user := r.PathValue("user")
	if !a.authorized(w, r, user) {
		return
	}
	list, err := a.store.RequestList(user, time.Now())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// handleRequestDelete closes one of the signed-in user's upload links.
func (a *api) handleRequestDelete(w http.ResponseWriter, r *http.Request) {
	user := r.PathValue("user")
	if !a.authorized(w, r, user) {
		return
	}
	ok, err := a.store.RequestDelete(user, r.PathValue("code"), time.Now())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if !ok {
		http.Error(w, "server: no such upload link", http.StatusNotFound)
		return
	}
	fmt.Fprint(w, "deleted")
}

// handleRequestInfo tells a sender's page about an open link; no login.
func (a *api) handleRequestInfo(w http.ResponseWriter, r *http.Request) {
	user, code := r.PathValue("user"), r.PathValue("code")
	link, ok, err := a.store.RequestGet(user, code, time.Now())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	keys, hasKeys, _ := a.store.KeysGet(user)
	if !ok || !hasKeys {
		a.missed(r)
		http.Error(w, errLinkClosed, http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, requestInfo{
		Note: link.Note, MaxBytes: link.MaxBytes, Expires: link.Expires, Public: keys.Public,
	})
}

// handleRequestUpload takes the one upload a link allows, sealed in the
// sender's browser to the user's inbox key; no login. The link closes
// as soon as the upload arrives, before its body is read, whether it
// then succeeds or not.
func (a *api) handleRequestUpload(w http.ResponseWriter, r *http.Request) {
	user, code := r.PathValue("user"), r.PathValue("code")
	link, ok, err := a.store.RequestUse(user, code, time.Now())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if !ok {
		a.missed(r)
		http.Error(w, errLinkClosed, http.StatusNotFound)
		return
	}
	a.log.Event("request.used", map[string]any{"ip": clientIP(r), "user": user})

	r.Body = http.MaxBytesReader(w, r.Body, link.MaxBytes+formSlack)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			http.Error(w, "server: the file is over this link's limit",
				http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "server: parsing upload: "+err.Error(), http.StatusBadRequest)
		return
	}
	defer r.MultipartForm.RemoveAll()
	file, header, err := r.FormFile("data")
	if err != nil {
		http.Error(w, "server: missing upload data", http.StatusBadRequest)
		return
	}
	defer file.Close()
	label := r.FormValue("label")
	if len(label) > maxLabelBytes {
		http.Error(w, "server: upload label too long", http.StatusBadRequest)
		return
	}
	if err := a.checkQuota(user, header.Size); err != nil {
		http.Error(w, "server: "+user+"'s storage is full", http.StatusInsufficientStorage)
		return
	}

	blobRef, err := saveBlob(a.dataDir, user, file)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if _, err := a.store.InboxAdd(user, index.InboxItem{
		From: "link " + code, Label: label, BlobRef: blobRef, Size: header.Size,
		SentAt: time.Now(),
	}, time.Now()); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	a.log.Event("request.upload", map[string]any{
		"ip": clientIP(r), "user": user, "bytes": header.Size,
	})
	fmt.Fprint(w, "received")
}
