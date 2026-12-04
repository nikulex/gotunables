package tunables

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"strconv"
	"strings"

	"github.com/nikulex/gotunables/internal/guard"
	"github.com/nikulex/gotunables/internal/page"
)

const protocol = 1

// Handler serves the source API and, when it is given one (WithPage), the settings page:
//
//	GET    /              the page
//	GET    /meta          {name, description, protocol}
//	GET    /schema        {fields: [{key, type, desc, default, value, modified, enum, min, max}]}
//	PUT    /values/{key}  {"value": ..., "rev": ...}  -> the updated field; 409 when rev (optional) is not its revision
//	DELETE /values/{key}  back to the default -> the updated field
//	GET    /sources/{name}/search?q=&limit=&offset=|after=  the entries of a data source that match -> {items: [{id, name, image}], more, next};
//	       a source that is read by a token takes after= (the next of the page before) instead of offset=
//	GET    /sources/{name}/items?id=&id=     the entries of these ids -> {items: [...]} (the ones that exist)
//	POST   /sync          what the other instances send, with a Store that is a Syncer (see the peers package)
//
// Mount it under a prefix with http.StripPrefix and a trailing slash:
//
//	mux.Handle("/tunables/", http.StripPrefix("/tunables", t.Handler()))
//
// Don't put it on a public listener: anyone who reaches it can change your settings (WithToken adds a bearer
// token, nothing more). Writes also require a JSON content type and a same-host Origin, and the reverse proxy
// must pass the original Host header.
func (t *Tunables[T]) Handler() http.Handler {
	if t.c.opts.page == nil {
		t.c.opts.log.Warn("tunables: Handler has no settings page: give WithPage(webui.HTML), or take API()")
	}
	mux := t.c.api()
	mux.HandleFunc("GET /{$}", t.c.serveUI)
	return mux
}

// API is Handler without the page: for an instance whose settings are edited somewhere else, in one place for all
// instances (see the hub package).
func (t *Tunables[T]) API() http.Handler { return t.c.api() }

type fieldDTO struct {
	Key       string   `json:"key"`
	Name      string   `json:"name,omitempty"`
	Type      string   `json:"type"`
	Item      string   `json:"item,omitempty"`
	UI        string   `json:"ui"`
	Precision *int     `json:"precision,omitempty"`
	Desc      string   `json:"desc,omitempty"`
	Default   any      `json:"default"`
	Value     any      `json:"value"`
	Modified  bool     `json:"modified"`
	Enum      []string `json:"enum,omitempty"`
	Min       any      `json:"min,omitempty"`
	Max       any      `json:"max,omitempty"`
	MinLen    *int     `json:"minlen,omitempty"`
	MaxLen    *int     `json:"maxlen,omitempty"`
	Source    string   `json:"source,omitempty"`
	Custom    bool     `json:"custom,omitempty"`
	Optional  bool     `json:"optional,omitempty"`
	Rev       string   `json:"rev,omitempty"`
}

func (c *core) api() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /meta", c.guard(false, c.handleMeta))
	mux.HandleFunc("GET /schema", c.guard(false, c.handleSchema))
	mux.HandleFunc("PUT /values/{key}", c.guard(true, c.handlePut))
	mux.HandleFunc("DELETE /values/{key}", c.guard(true, c.handleDelete))
	mux.HandleFunc("GET /sources/{name}/search", c.guard(false, c.handleSourceSearch))
	mux.HandleFunc("GET /sources/{name}/items", c.guard(false, c.handleSourceItems))
	if s, ok := c.opts.store.(Syncer); ok {
		mux.HandleFunc("POST /sync", c.guard(true, s.ServeSync))
	}
	return mux
}

func (c *core) serveUI(w http.ResponseWriter, _ *http.Request) {
	if c.opts.page == nil {
		c.writeError(w, http.StatusNotFound, "there is no settings page here: see tunables.WithPage")
		return
	}
	if err := page.Serve(w, c.page()); err != nil {
		c.opts.log.Warn("tunables: write ui", "error", err)
	}
}

const (
	htmlTitle = `<title>tunables</title>`
	htmlName  = `<span class="bar-title" id="name">tunables</span>`
	htmlHero  = `<h1 class="hero-title" id="heroName">tunables</h1>`
	htmlDesc  = `<p class="hero-desc" id="desc"></p>`
	htmlBoot  = `<script type="application/json" id="boot">null</script>`
)

func (c *core) page() []byte {
	if c.opts.token != "" {
		return c.opts.page
	}
	s := c.state.Load()
	tag := fmt.Sprintf(`"%s-%d"`, c.nonce, s.version)
	boot, err := json.Marshal(map[string]any{"meta": c.metaPayload(), "schema": c.schemaPayload(), "items": c.itemsPayload(s), "tag": tag})
	if err != nil {
		c.opts.log.Warn("tunables: preload the page", "error", err)
		return c.opts.page
	}
	name := html.EscapeString(c.opts.name)
	return []byte(strings.NewReplacer(
		htmlTitle, "<title>"+name+" · tunables</title>",
		htmlName, `<span class="bar-title" id="name">`+name+`</span>`,
		htmlHero, `<h1 class="hero-title" id="heroName">`+name+`</h1>`,
		htmlDesc, `<p class="hero-desc" id="desc">`+html.EscapeString(strings.TrimSpace(c.opts.description))+`</p>`,
		htmlBoot, `<script type="application/json" id="boot">`+string(boot)+`</script>`,
	).Replace(string(c.opts.page)))
}

func (c *core) guard(write bool, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if status, reason := guard.Check(r, c.opts.token, write); status != 0 {
			c.writeError(w, status, reason)
			return
		}
		next(w, r)
	}
}

func (c *core) metaPayload() map[string]any {
	return map[string]any{
		"name":        c.opts.name,
		"description": c.opts.description,
		"protocol":    protocol,
	}
}

func (c *core) schemaPayload() map[string]any {
	s := c.state.Load()
	fields := make([]fieldDTO, 0, len(c.fields))
	for _, f := range c.fields {
		fields = append(fields, c.dto(f, s))
	}
	groups := make([]groupDTO, 0, len(c.groups))
	for _, g := range c.groups {
		groups = append(groups, groupDTO{Key: g.key, Name: g.name, Desc: g.desc, Rule: g.rule, Collapsed: g.collapsed, Feature: g.feature, Section: g.section})
	}
	sets := make([]groupSetDTO, 0, len(c.groupSets))
	for _, gs := range c.groupSets {
		sets = append(sets, c.groupSetDTO(gs, s))
	}
	return map[string]any{"groups": groups, "fields": fields, "groupSets": sets}
}

func (c *core) handleMeta(w http.ResponseWriter, _ *http.Request) {
	c.writeJSON(w, http.StatusOK, c.metaPayload())
}

func (c *core) handleSchema(w http.ResponseWriter, r *http.Request) {
	tag := fmt.Sprintf(`"%s-%d"`, c.nonce, c.state.Load().version)
	w.Header().Set("ETag", tag)
	if r.Header.Get("If-None-Match") == tag {
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNotModified)
		return
	}
	c.writeJSON(w, http.StatusOK, c.schemaPayload())
}

func (c *core) handlePut(w http.ResponseWriter, r *http.Request) {
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		c.writeError(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
		return
	}
	var body struct {
		Value json.RawMessage `json:"value"`
		Rev   string          `json:"rev"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		c.writeError(w, http.StatusBadRequest, "body must be {\"value\": ...}")
		return
	}
	key := r.PathValue("key")
	c.respondChange(w, key, c.set(key, body.Value, body.Rev))
}

func (c *core) handleDelete(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	c.respondChange(w, key, c.reset(key))
}

func (c *core) respondChange(w http.ResponseWriter, key string, err error) {
	switch {
	case errors.Is(err, ErrChanged):
		c.writeError(w, http.StatusConflict, "it was changed in the meantime")
	case errors.Is(err, ErrUnknownKey):
		c.writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrInvalidValue):
		msg := err.Error()
		var ve *valueError
		if errors.As(err, &ve) {
			msg = ve.reason
		}
		c.writeError(w, http.StatusBadRequest, msg)
	case err != nil:
		c.opts.log.Error("tunables: change failed", "key", key, "error", err)
		c.writeError(w, http.StatusInternalServerError, "could not save the change")
	default:
		if gs, ok := c.groupByKey[key]; ok {
			c.writeJSON(w, http.StatusOK, c.groupSetDTO(gs, c.state.Load()))
			return
		}
		c.writeJSON(w, http.StatusOK, c.dto(c.byKey[key], c.state.Load()))
	}
}

type groupDTO struct {
	Key       string `json:"key"`
	Name      string `json:"name,omitempty"`
	Desc      string `json:"desc,omitempty"`
	Rule      bool   `json:"rule,omitempty"`
	Collapsed bool   `json:"collapsed,omitempty"`
	Feature   bool   `json:"feature,omitempty"`
	Section   string `json:"section,omitempty"`
}

func (c *core) dto(f *field, s *snapshot) fieldDTO {
	d := c.dtoOf(f, f.read(s.cfg.Elem().FieldByIndex(f.index)))
	d.Rev = c.revOf(d.Value)
	return d
}

func (c *core) dtoOf(f *field, cur any) fieldDTO {
	item := f
	d := fieldDTO{MinLen: f.minLen, MaxLen: f.maxLen, Source: f.source, Custom: f.custom, Optional: f.ptr}
	if f.collection() {
		item = f.elem
		d.Item = item.apiType()
	}
	d.Key, d.Name, d.Type, d.UI, d.Desc = f.key, f.name, f.apiType(), f.ui, f.desc
	d.Precision, d.Enum, d.Min, d.Max = item.prec, item.enum, item.bound(item.min), item.bound(item.max)
	d.Default, d.Value, d.Modified = jsonValue(f.def), jsonValue(cur), !f.same(cur, f.def)
	return d
}

func (c *core) writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		c.opts.log.Warn("tunables: write response", "error", err)
	}
}

func (c *core) writeError(w http.ResponseWriter, status int, msg string) {
	c.writeJSON(w, status, map[string]string{"error": msg})
}

func (c *core) handleSourceSearch(w http.ResponseWriter, r *http.Request) {
	src, ok := c.sources[r.PathValue("name")]
	if !ok {
		c.writeError(w, http.StatusNotFound, "unknown source")
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if rs := []rune(q); len(rs) > sourceMaxQuery {
		q = string(rs[:sourceMaxQuery])
	}
	limit, offset := sourceDefLimit, 0
	if s := r.URL.Query().Get("limit"); s != "" {
		if n, err := strconv.Atoi(s); err == nil {
			limit = min(max(n, 1), sourceMaxLimit)
		}
	}
	if s := r.URL.Query().Get("offset"); s != "" {
		if n, err := strconv.Atoi(s); err == nil {
			offset = min(max(n, 0), sourceMaxOffset)
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), sourceTimeout)
	defer cancel()
	if src.searchToken != nil {
		token := r.URL.Query().Get("after")
		if len([]rune(token)) > sourceMaxToken {
			c.writeError(w, http.StatusBadRequest, "the token is too long")
			return
		}
		items, next, err := src.searchToken(ctx, q, limit, token)
		if err != nil {
			c.opts.log.Error("tunables: source search failed", "source", src.name, "error", err)
			c.writeError(w, http.StatusBadGateway, "the source did not answer")
			return
		}
		if len([]rune(next)) > sourceMaxToken {
			c.opts.log.Error("tunables: source token is too long", "source", src.name)
			next = ""
		}
		c.writeJSON(w, http.StatusOK, map[string]any{"items": cut(items, limit), "more": next != "", "next": next})
		return
	}
	items, err := src.search(ctx, q, limit+1, offset)
	if err != nil {
		c.opts.log.Error("tunables: source search failed", "source", src.name, "error", err)
		c.writeError(w, http.StatusBadGateway, "the source did not answer")
		return
	}
	more := len(items) > limit
	c.writeJSON(w, http.StatusOK, map[string]any{"items": cut(items, limit), "more": more})
}

func (c *core) handleSourceItems(w http.ResponseWriter, r *http.Request) {
	src, ok := c.sources[r.PathValue("name")]
	if !ok {
		c.writeError(w, http.StatusNotFound, "unknown source")
		return
	}
	texts := r.URL.Query()["id"]
	if len(texts) > sourceMaxItemIDs {
		c.writeError(w, http.StatusBadRequest, "too many ids")
		return
	}
	ids := make([]any, 0, len(texts))
	for _, t := range texts {
		id, err := src.parseID(t)
		if err != nil {
			c.writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		c.writeJSON(w, http.StatusOK, map[string]any{"items": []sourceItem{}})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), sourceTimeout)
	defer cancel()
	items, err := src.get(ctx, ids)
	if err != nil {
		c.opts.log.Error("tunables: source get failed", "source", src.name, "error", err)
		c.writeError(w, http.StatusBadGateway, "the source did not answer")
		return
	}
	c.writeJSON(w, http.StatusOK, map[string]any{"items": cut(items, len(ids))})
}

func cut(items []sourceItem, n int) []sourceItem {
	if items == nil {
		return []sourceItem{}
	}
	return items[:min(len(items), n)]
}
