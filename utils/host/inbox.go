package host

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"wcp/utils/index"
)

// maxKeysBytes caps a key-pair upload: two short base64 strings.
const maxKeysBytes = 8 << 10

// inboxRoutes registers the post/inbox handlers on mux.
func (a *api) inboxRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /{user}/keys", a.handleKeysGet)
	mux.HandleFunc("PUT /{user}/keys", a.handleKeysSet)
	mux.HandleFunc("POST /{user}/inbox", a.handlePost)
	mux.HandleFunc("GET /{user}/inbox", a.handleInboxList)
	mux.HandleFunc("GET /{user}/inbox/{id}", a.handleInboxGet)
	mux.HandleFunc("DELETE /{user}/inbox/{id}", a.handleInboxDelete)
}

// handleKeysGet replies with user's post keys: the public key to any
// signed-in user named by ?as=, the sealed private key too to user.
func (a *api) handleKeysGet(w http.ResponseWriter, r *http.Request) {
	user, asker := r.PathValue("user"), r.URL.Query().Get("as")
	if asker == "" {
		asker = user
	}
	if !a.authorized(w, r, asker) {
		return
	}
	if !a.store.HasUser(user) {
		http.Error(w, "server: no such user", http.StatusNotFound)
		return
	}
	keys, ok, err := a.store.KeysGet(user)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if !ok {
		http.Error(w, "server: "+user+" has no post keys yet", http.StatusNotFound)
		return
	}
	if asker != user {
		keys.SealedPrivate = ""
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(keys)
}

// handleKeysSet stores user's post keys, once: later calls are refused
// so a device cannot replace the pair the others already use.
func (a *api) handleKeysSet(w http.ResponseWriter, r *http.Request) {
	user := r.PathValue("user")
	if !a.authorized(w, r, user) {
		return
	}
	if _, ok, err := a.store.KeysGet(user); err != nil || ok {
		if ok {
			http.Error(w, "server: post keys are already set", http.StatusConflict)
		} else {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}
	var keys index.Keys
	body := http.MaxBytesReader(w, r.Body, maxKeysBytes)
	if err := json.NewDecoder(body).Decode(&keys); err != nil || keys.Public == "" ||
		keys.SealedPrivate == "" {
		http.Error(w, "server: keys need public and sealed_private", http.StatusBadRequest)
		return
	}
	if err := a.store.KeysSet(user, keys); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	fmt.Fprint(w, "ok")
}

// handlePost stores a sealed item from the signed-in ?from= user in
// user's inbox, against user's storage.
func (a *api) handlePost(w http.ResponseWriter, r *http.Request) {
	user, from := r.PathValue("user"), r.URL.Query().Get("from")
	if !a.authorized(w, r, from) {
		return
	}
	if !a.store.HasUser(user) {
		http.Error(w, "server: no such user", http.StatusNotFound)
		return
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
	id, err := a.store.InboxAdd(user, index.InboxItem{
		From: from, Label: label, BlobRef: blobRef, Size: header.Size,
		SentAt: time.Now(),
	}, time.Now())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	a.log.Event("post", map[string]any{
		"ip": clientIP(r), "from": from, "to": user, "bytes": header.Size,
	})
	fmt.Fprint(w, id)
}

// handleInboxList replies with user's inbox as a JSON array.
func (a *api) handleInboxList(w http.ResponseWriter, r *http.Request) {
	user := r.PathValue("user")
	if !a.authorized(w, r, user) {
		return
	}
	items, err := a.store.InboxList(user, time.Now())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	for i := range items {
		items[i].BlobRef = ""
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(items)
}

// handleInboxGet serves one inbox item's sealed body.
func (a *api) handleInboxGet(w http.ResponseWriter, r *http.Request) {
	user := r.PathValue("user")
	if !a.authorized(w, r, user) {
		return
	}
	item, ok, err := a.store.InboxGet(user, r.PathValue("id"), time.Now())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if !ok {
		http.Error(w, "server: no such inbox item", http.StatusNotFound)
		return
	}
	a.writeBlob(w, index.Entry{BlobRef: item.BlobRef})
}

// handleInboxDelete removes one inbox item.
func (a *api) handleInboxDelete(w http.ResponseWriter, r *http.Request) {
	user := r.PathValue("user")
	if !a.authorized(w, r, user) {
		return
	}
	ok, err := a.store.InboxDelete(user, r.PathValue("id"), time.Now())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if !ok {
		http.Error(w, "server: no such inbox item", http.StatusNotFound)
		return
	}
	fmt.Fprint(w, "deleted")
}
