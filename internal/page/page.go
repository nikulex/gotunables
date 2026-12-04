package page

import "net/http"

func Serve(w http.ResponseWriter, html []byte) error {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; img-src https: data:")
	h.Set("X-Content-Type-Options", "nosniff")
	_, err := w.Write(html)
	return err
}
