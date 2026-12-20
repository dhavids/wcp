package host

import (
	"embed"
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
	"Content-Security-Policy": "default-src 'self'; frame-ancestors 'none'; " +
		"base-uri 'none'; form-action 'self'",
	"X-Content-Type-Options": "nosniff",
	"Referrer-Policy":        "no-referrer",
	"Cache-Control":          "no-cache",
}

var webTypes = map[string]string{
	".html": "text/html; charset=utf-8",
	".js":   "text/javascript; charset=utf-8",
	".css":  "text/css; charset=utf-8",
}

// Helpers

func (a *api) webRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", servePage)
	mux.HandleFunc("GET /{user}", servePage)
	// Usernames have no dots, so these never shadow a user's page
	for _, file := range []string{"app.js", "crypto.js", "style.css"} {
		mux.HandleFunc("GET /"+file, func(w http.ResponseWriter, r *http.Request) {
			serveEmbedded(w, "web/"+file)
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
	serveEmbedded(w, "web/index.html", noReuse)
}

// noReuse stops a browser reusing a stored copy: a page and the
// encrypted upload it fetches share a URL, told apart by Accept, so
// going back to a share must not show its ciphertext.
func noReuse(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Vary", "Accept, Sec-Fetch-Dest")
}

// serveEmbedded serves one of the page's files; extra adjusts the
// headers after the shared ones.
func serveEmbedded(
	w http.ResponseWriter, name string, extra ...func(http.ResponseWriter),
) {
	data, err := webFiles.ReadFile(name)
	contentType, known := webTypes[path.Ext(name)]
	if err != nil || !known {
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
