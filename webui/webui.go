// Package webui holds the settings page: one HTML file of tuneboard, embedded so that an app can serve it itself.
// index.html and version.go are generated, see README.md.
package webui

import (
	_ "embed"
	"net/http"
)

//go:generate go run fetch.go v0.4.1

// HTML is the page. The server fills in the name, the description and the current values (see the markers in
// handler.go of gotunables); the page works without them too and then loads everything itself.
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
