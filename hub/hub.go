// Package hub is the settings of many apps on one server of their own: it serves the page, and passes what the
// page asks on to an instance of the app, which it finds by a Discovery. The instances mount only the API
// (Tunables.API) on a private network, and no page.
//
//	h, err := hub.New([]hub.App{{Name: "shop", Instances: peers.DNS("http://shop-headless:9090/"), Token: appToken}},
//		hub.WithPage(webui.HTML), hub.WithToken(peopleToken))
//	http.ListenAndServe("127.0.0.1:6767", h) // the page of "shop" is at /shop/
//
// The hub holds no settings: the apps keep them, check the changes and answer the data sources, so a hub needs
// nothing of their types. A change goes to one instance; the others get it through the Store they share (store/pg)
// or by themselves (the peers package).
package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/nikulex/gotunables/internal/guard"
	"github.com/nikulex/gotunables/internal/page"
	"github.com/nikulex/gotunables/peers"
)

const (
	maxRequest = 1 << 16 // as the apps take
	timeout    = 10 * time.Second
)

// App is one app whose settings the hub edits.
type App struct {
	Name      string          // in the address of its page: letters, digits, '-' and '_'
	Instances peers.Discovery // the base URLs of the API of its instances
	Token     string          // the one of its tunables.WithToken
}

var appName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// Option configures New.
type Option func(*hub)

// WithToken asks the people who use the hub for this token. Without it keep the hub off public networks.
func WithToken(token string) Option { return func(h *hub) { h.token = token } }

// WithPage is the settings page of the apps, which a hub has to be given: webui.HTML of the module
// github.com/nikulex/gotunables/webui.
func WithPage(html []byte) Option { return func(h *hub) { h.page = html } }

// WithClient sets the HTTP client that reaches the instances.
func WithClient(c *http.Client) Option { return func(h *hub) { h.client = c } }

// WithLogger sets the logger (default: slog.Default()).
func WithLogger(l *slog.Logger) Option { return func(h *hub) { h.log = l } }

type hub struct {
	token  string
	page   []byte
	client *http.Client
	log    *slog.Logger
	names  []string
	apps   map[string]*app
}

type app struct {
	App

	mu   sync.Mutex
	last string // the instance that answered: it is asked again, so the page sees what it changed
}

// New returns the handler of a hub. Mount it under a prefix with http.StripPrefix and a trailing slash.
func New(apps []App, opts ...Option) (http.Handler, error) {
	h := &hub{client: &http.Client{Timeout: timeout}, log: slog.Default(), apps: map[string]*app{}}
	for _, o := range opts {
		o(h)
	}
	if h.page == nil {
		return nil, errors.New("hub: there is no settings page: give hub.WithPage(webui.HTML)")
	}
	for _, a := range apps {
		if !appName.MatchString(a.Name) {
			return nil, fmt.Errorf("hub: the name %q must be letters, digits, '-' and '_'", a.Name)
		}
		if a.Instances == nil {
			return nil, fmt.Errorf("hub: app %q has no way to find its instances", a.Name)
		}
		if h.apps[a.Name] != nil {
			return nil, fmt.Errorf("hub: app %q is there twice", a.Name)
		}
		h.apps[a.Name] = &app{App: a}
		h.names = append(h.names, a.Name)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", h.index)
	mux.HandleFunc("GET /{app}", h.with(func(w http.ResponseWriter, _ *http.Request, a *app) { redirect(w, a.Name+"/") }))
	mux.HandleFunc("GET /{app}/{$}", h.with(func(w http.ResponseWriter, _ *http.Request, _ *app) {
		if err := page.Serve(w, h.page); err != nil {
			h.log.Warn("hub: write ui", "error", err)
		}
	}))
	// only what the page asks: what the instances say to each other (/sync) does not go through
	mux.HandleFunc("GET /{app}/meta", h.pass(false, "meta"))
	mux.HandleFunc("GET /{app}/schema", h.pass(false, "schema"))
	mux.HandleFunc("GET /{app}/sources/{source}/search", h.pass(false, "sources", "{source}", "search"))
	mux.HandleFunc("GET /{app}/sources/{source}/items", h.pass(false, "sources", "{source}", "items"))
	mux.HandleFunc("PUT /{app}/values/{key}", h.pass(true, "values", "{key}"))
	mux.HandleFunc("DELETE /{app}/values/{key}", h.pass(true, "values", "{key}"))
	return mux, nil
}

// redirect sends the page to a relative address: http.Redirect would lose a prefix the hub is mounted under.
func redirect(w http.ResponseWriter, to string) {
	w.Header().Set("Location", to)
	w.WriteHeader(http.StatusFound)
}

func (h *hub) index(w http.ResponseWriter, _ *http.Request) {
	if len(h.names) == 1 {
		redirect(w, h.names[0]+"/")
		return
	}
	var b strings.Builder
	b.WriteString(`<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>tunables</title><style>:root{color-scheme:light dark}body{font:16px/2 system-ui,sans-serif;margin:2rem}</style><h1>tunables</h1>`)
	for _, n := range h.names {
		fmt.Fprintf(&b, `<div><a href="%s/">%s</a></div>`, html.EscapeString(n), html.EscapeString(n))
	}
	if err := page.Serve(w, []byte(b.String())); err != nil {
		h.log.Warn("hub: write the list of apps", "error", err)
	}
}

func (h *hub) with(next func(http.ResponseWriter, *http.Request, *app)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		a := h.apps[r.PathValue("app")]
		if a == nil {
			h.fail(w, http.StatusNotFound, "unknown app")
			return
		}
		next(w, r, a)
	}
}

// pass sends a request of the page on to an instance; the parts of its path in braces are those of the request.
func (h *hub) pass(write bool, parts ...string) http.HandlerFunc {
	return h.with(func(w http.ResponseWriter, r *http.Request, a *app) {
		if status, reason := guard.Check(r, h.token, write); status != 0 {
			h.fail(w, status, reason)
			return
		}
		path := ""
		for _, p := range parts {
			if name, ok := strings.CutPrefix(p, "{"); ok {
				p = url.PathEscape(r.PathValue(strings.TrimSuffix(name, "}")))
			}
			path += "/" + p
		}
		if r.URL.RawQuery != "" {
			path += "?" + r.URL.RawQuery
		}
		h.forward(w, r, a, path)
	})
}

// instances is where the app runs, the one that answered last in front.
func (a *app) instances(ctx context.Context) ([]string, error) {
	found, err := a.Instances.Peers(ctx)
	if err != nil {
		return nil, err
	}
	found = slices.Clone(found)
	slices.Sort(found)
	a.mu.Lock()
	defer a.mu.Unlock()
	if i := slices.Index(found, a.last); i > 0 {
		found[0], found[i] = found[i], found[0]
	}
	return found, nil
}

func (a *app) answered(base string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.last = base
}

// forward asks the instances in turn until one answers. A change that may have reached an instance is not sent
// to another one.
func (h *hub) forward(w http.ResponseWriter, r *http.Request, a *app, path string) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequest))
	if err != nil {
		h.fail(w, http.StatusBadRequest, "cannot read the request")
		return
	}
	urls, err := a.instances(r.Context())
	if err != nil {
		h.log.Error("hub: cannot find the instances", "app", a.Name, "error", err)
		h.fail(w, http.StatusBadGateway, "cannot find the instances of the app")
		return
	}
	for _, base := range urls {
		req, err := http.NewRequestWithContext(r.Context(), r.Method, strings.TrimRight(base, "/")+path, bytes.NewReader(body))
		if err != nil {
			h.log.Error("hub: bad address of an instance", "app", a.Name, "instance", base, "error", err)
			continue
		}
		for _, name := range []string{"Content-Type", "If-None-Match"} {
			if v := r.Header.Get(name); v != "" {
				req.Header.Set(name, v)
			}
		}
		if a.Token != "" {
			req.Header.Set("Authorization", "Bearer "+a.Token)
		}
		res, err := h.client.Do(req)
		if err != nil {
			if r.Context().Err() != nil {
				return // the page went away
			}
			h.log.Warn("hub: an instance does not answer", "app", a.Name, "instance", base, "error", err)
			var op *net.OpError
			if r.Method == http.MethodGet || (errors.As(err, &op) && op.Op == "dial") {
				continue
			}
			h.fail(w, http.StatusBadGateway, "the instance did not answer: check whether the change was made")
			return
		}
		a.answered(base)
		h.answer(w, a, res)
		return
	}
	h.fail(w, http.StatusBadGateway, "no instance of the app answers")
}

func (h *hub) answer(w http.ResponseWriter, a *app, res *http.Response) {
	defer func() {
		if err := res.Body.Close(); err != nil {
			h.log.Warn("hub: close the answer", "app", a.Name, "error", err)
		}
	}()
	if res.StatusCode == http.StatusUnauthorized { // not the token of the person: asking them for one would not help
		h.log.Error("hub: the app refused the token", "app", a.Name)
		h.fail(w, http.StatusBadGateway, "the app refused the token of the hub")
		return
	}
	for _, name := range []string{"Content-Type", "Cache-Control", "ETag"} {
		if v := res.Header.Get(name); v != "" {
			w.Header().Set(name, v)
		}
	}
	w.WriteHeader(res.StatusCode)
	if _, err := io.Copy(w, res.Body); err != nil {
		h.log.Warn("hub: pass the answer on", "app", a.Name, "error", err)
	}
}

func (h *hub) fail(w http.ResponseWriter, status int, reason string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(map[string]string{"error": reason}); err != nil {
		h.log.Warn("hub: write response", "error", err)
	}
}
