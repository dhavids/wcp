package host

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"net/http"
	"path"
	"strings"
)

// webFiles is the browser page: index.html plus its script and styles.
//
//go:embed web
var webFiles embed.FS

// pageHeaders keep the page to its own scripts and styles and out of
// other sites' frames.
var pageHeaders = map[string]string{
	"Content-Security-Policy": "default-src 'self'; img-src 'self' data:; " +
		"frame-ancestors 'none'; base-uri 'none'; form-action 'self'",
	"X-Content-Type-Options": "nosniff",
	"Referrer-Policy":        "no-referrer",
	"Cache-Control":          "no-cache",
}

var webTypes = map[string]string{
	".html": "text/html; charset=utf-8",
	".js":   "text/javascript; charset=utf-8",
	".css":  "text/css; charset=utf-8",
}

// webAssets are the files the page loads; its links to them carry a
// hash of their contents, so a proxy or browser that keeps an old copy
// never serves it to a newer page.
var webAssets = []string{
	"app.js", "box.js", "crypto.js", "nacl.js", "style.css", "zip.js",
}

// pageHTML is index.html with its asset links versioned.
var pageHTML = versionLinks()

// Helpers

func versionLinks() []byte {
	page, err := webFiles.ReadFile("web/index.html")
	if err != nil {
		panic(err)
	}
	html := string(page)
	for _, file := range webAssets {
		data, err := webFiles.ReadFile("web/" + file)
		if err != nil {
			panic(err)
		}
		sum := sha256.Sum256(data)
		link := `"/` + file + `"`
		html = strings.ReplaceAll(html, link,
			`"/`+file+"?v="+hex.EncodeToString(sum[:6])+`"`)
	}
	return []byte(html)
}

func (a *api) webRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", servePage)
	mux.HandleFunc("GET /{user}", servePage)
	// Usernames have no dots, so these never shadow a user's page
	for _, file := range webAssets {
		mux.HandleFunc("GET /"+file, func(w http.ResponseWriter, r *http.Request) {
			data, _ := webFiles.ReadFile("web/" + file)
			serveData(w, file, data, keepIfVersioned(r))
		})
	}
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
}

// wantsPage reports whether r is a browser opening a link, rather than a
// script fetching data from the same path.
func wantsPage(r *http.Request) bool {
	return r.Header.Get("Sec-Fetch-Dest") == "document" ||
		strings.Contains(r.Header.Get("Accept"), "text/html")
}

func servePage(w http.ResponseWriter, r *http.Request) {
	serveData(w, "index.html", pageHTML, noReuse)
}

// keepIfVersioned lets a request that names the asset's version keep
// it for a year, since that link changes with the contents.
func keepIfVersioned(r *http.Request) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		if r.URL.Query().Get("v") != "" {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
	}
}

// noReuse stops a browser reusing a stored copy: a page and the
// encrypted upload it fetches share a URL, told apart by Accept, so
// going back to a share must not show its ciphertext.
func noReuse(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Vary", "Accept, Sec-Fetch-Dest")
}

// serveData serves one of the page's files; extra adjusts the headers
// after the shared ones.
func serveData(
	w http.ResponseWriter, name string, data []byte,
	extra ...func(http.ResponseWriter),
) {
	contentType, known := webTypes[path.Ext(name)]
	if !known {
		http.NotFound(w, nil)
		return
	}
	for k, v := range pageHeaders {
		w.Header().Set(k, v)
	}
	for _, adjust := range extra {
		adjust(w)
	}
	w.Header().Set("Content-Type", contentType)
	w.Write(data)
}
