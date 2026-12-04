package guard

import (
	"crypto/subtle"
	"net/http"
	"net/url"
	"strings"
)

func Check(r *http.Request, token string, write bool) (status int, reason string) {
	if token != "" {
		got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
			return http.StatusUnauthorized, "missing or wrong token"
		}
	}
	if write {
		if o := r.Header.Get("Origin"); o != "" {
			u, err := url.Parse(o)
			if err != nil || u.Host != r.Host {
				return http.StatusForbidden, "cross-origin write"
			}
		}
	}
	return 0, ""
}
