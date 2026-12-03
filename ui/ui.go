// Package ui holds the web UI of gotunables: one HTML file, no build step. It is a package of its own
// so that it can live in a repository of its own later; the handler only serves HTML.
package ui

import (
	_ "embed"
	"net/http"
)

// HTML is the page. The server fills in the name, the description and the current values (see the markers in
// handler.go); the page works without them too and then loads everything itself.
//
//go:embed index.html
var HTML []byte

// Serve answers with the page (HTML, or HTML filled in) and the headers it is to be served with.
func Serve(w http.ResponseWriter, page []byte) error {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; img-src https: data:")
	h.Set("X-Content-Type-Options", "nosniff")
	_, err := w.Write(page)
	return err
}
