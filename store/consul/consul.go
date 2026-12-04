// Package consul keeps gotunables settings, as YAML, in a key of the KV store of Consul and syncs running instances
// instantly with blocking queries. It asks the HTTP API itself and needs no library of Consul.
//
//	t, err := tunables.New(Config{}, tunables.WithStore(consul.New("http://127.0.0.1:8500", "shop/settings")))
//	defer t.Close()
package consul

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/nikulex/gotunables/internal/kv"
)

// how long Consul holds a blocking query when nothing changes
const wait = "5m"

// Store implements tunables.Store, tunables.Watcher and tunables.Updater.
type Store struct{ *kv.Store }

type options struct {
	config kv.Config
	token  string
	client *http.Client
}

// Option configures New.
type Option func(*options)

// WithCodec writes the settings in another form than YAML, e.g. json.Marshal and json.Unmarshal.
func WithCodec(marshal func(any) ([]byte, error), unmarshal func([]byte, any) error) Option {
	return func(o *options) { o.config.Marshal, o.config.Unmarshal = marshal, unmarshal }
}

// WithToken is the ACL token; it needs to read and write the key.
func WithToken(token string) Option { return func(o *options) { o.token = token } }

// WithClient is the client the API is asked with, e.g. one that trusts its certificate. It must not time out sooner
// than a blocking query of 5 minutes: every other request is bounded anyway.
func WithClient(client *http.Client) Option { return func(o *options) { o.client = client } }

// New returns a Store that keeps the settings under the key of the Consul at address.
func New(address, key string, opts ...Option) *Store {
	o := options{config: kv.Config{Marshal: marshalYAML, Unmarshal: unmarshalYAML}, client: http.DefaultClient}
	for _, opt := range opts {
		opt(&o)
	}
	segments := strings.Split(strings.Trim(key, "/"), "/")
	for i, s := range segments {
		segments[i] = url.PathEscape(s)
	}
	u := strings.TrimRight(address, "/") + "/v1/kv/" + strings.Join(segments, "/")
	return &Store{kv.New("consul "+key, backend{url: u, token: o.token, client: o.client}, o.config)}
}

type backend struct {
	url, token string
	client     *http.Client
}

func (b backend) do(ctx context.Context, method string, query url.Values, body []byte) (status int, index uint64, answer []byte, err error) {
	req, err := http.NewRequestWithContext(ctx, method, b.url+"?"+query.Encode(), bytes.NewReader(body))
	if err != nil {
		return 0, 0, nil, err
	}
	if b.token != "" {
		req.Header.Set("X-Consul-Token", b.token)
	}
	res, err := b.client.Do(req)
	if err != nil {
		return 0, 0, nil, fmt.Errorf("ask Consul: %w", err)
	}
	defer func() {
		if e := res.Body.Close(); e != nil && err == nil {
			err = e
		}
	}()
	if answer, err = io.ReadAll(res.Body); err != nil {
		return 0, 0, nil, err
	}
	// a key that is not there is a 404 with the index; anything else but 200 is a failure
	if res.StatusCode != http.StatusOK && (method != http.MethodGet || res.StatusCode != http.StatusNotFound) {
		return 0, 0, nil, fmt.Errorf("Consul answers %s: %s", res.Status, strings.TrimSpace(string(answer)))
	}
	if h := res.Header.Get("X-Consul-Index"); h != "" {
		if index, err = strconv.ParseUint(h, 10, 64); err != nil {
			return 0, 0, nil, fmt.Errorf("the index of Consul: %w", err)
		}
	}
	return res.StatusCode, index, answer, nil
}

func (b backend) Get(ctx context.Context) ([]byte, string, error) {
	status, _, answer, err := b.do(ctx, http.MethodGet, url.Values{}, nil)
	if err != nil || status == http.StatusNotFound {
		return nil, "", err
	}
	var found []struct {
		Value       []byte
		ModifyIndex uint64
	}
	if err := json.Unmarshal(answer, &found); err != nil {
		return nil, "", fmt.Errorf("read the answer of Consul: %w", err)
	}
	if len(found) != 1 {
		return nil, "", fmt.Errorf("Consul gives %d keys", len(found))
	}
	return found[0].Value, strconv.FormatUint(found[0].ModifyIndex, 10), nil
}

func (b backend) Put(ctx context.Context, data []byte, version string) error {
	if version == "" {
		version = "0" // only if the key is not there
	}
	_, _, answer, err := b.do(ctx, http.MethodPut, url.Values{"cas": {version}}, data)
	if err != nil {
		return err
	}
	switch strings.TrimSpace(string(answer)) {
	case "true":
		return nil
	case "false":
		return kv.ErrChanged
	}
	return errors.New("Consul gives an answer that is neither true nor false")
}

func (b backend) Listen(ctx context.Context, ready, changed func()) error {
	start, cancel := context.WithTimeout(ctx, kv.Timeout)
	defer cancel()
	_, index, _, err := b.do(start, http.MethodGet, url.Values{}, nil)
	if err != nil {
		return err
	}
	ready()
	for {
		_, next, _, err := b.do(ctx, http.MethodGet, url.Values{"index": {strconv.FormatUint(index, 10)}, "wait": {wait}}, nil)
		if err != nil {
			return err
		}
		if next == 0 {
			return errors.New("Consul gives no index to wait on")
		}
		if next != index {
			index = next
			changed()
		}
	}
}
