// Package kubernetes keeps gotunables settings in a ConfigMap and syncs running instances instantly with a watch. It
// asks the API itself and needs no library of Kubernetes.
//
//	t, err := tunables.New(Config{}, tunables.WithStore(kubernetes.New("shop-settings")))
//	defer t.Close()
//
// Inside a cluster nothing more is needed than the rights on configmaps in the namespace: see README.md.
package kubernetes

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/nikulex/gotunables/internal/kv"
)

// where a pod finds what it asks the API with
const account = "/var/run/secrets/kubernetes.io/serviceaccount"

// Store implements tunables.Store, tunables.Watcher and tunables.Updater.
type Store struct{ *kv.Store }

type options struct {
	config         kv.Config
	namespace, key string
	api, token     string
	client         *http.Client
}

// Option configures New.
type Option func(*options)

// WithCodec writes the settings in another form than JSON, e.g. yaml.Marshal and yaml.Unmarshal; see WithKey.
func WithCodec(marshal func(any) ([]byte, error), unmarshal func([]byte, any) error) Option {
	return func(o *options) { o.config.Marshal, o.config.Unmarshal = marshal, unmarshal }
}

// WithNamespace is that of the ConfigMap (default: that of the pod).
func WithNamespace(namespace string) Option { return func(o *options) { o.namespace = namespace } }

// WithKey is the entry of the ConfigMap the settings are in (default: "tunables.json"). The others are left alone.
func WithKey(key string) Option { return func(o *options) { o.key = key } }

// WithAPI asks an API from outside the cluster: its address, a bearer token and a client that trusts its
// certificate (nil: the default one). The client must not time out, or the watch ends with it.
func WithAPI(address, token string, client *http.Client) Option {
	return func(o *options) { o.api, o.token, o.client = address, token, client }
}

// New returns a Store that keeps the settings in the ConfigMap of that name; it is made at the first change.
func New(name string, opts ...Option) *Store {
	o := options{config: kv.Defaults(), key: "tunables.json"}
	for _, opt := range opts {
		opt(&o)
	}
	return &Store{kv.New("configmap "+name, &backend{options: o, name: name}, o.config)}
}

type backend struct {
	options
	name string

	mu     sync.Mutex
	inside *http.Client // trusts the certificate of the cluster; made once
}

type configMap struct {
	APIVersion string            `json:"apiVersion,omitempty"`
	Kind       string            `json:"kind,omitempty"`
	Metadata   metadata          `json:"metadata"`
	Data       map[string]string `json:"data,omitempty"`
}

type metadata struct {
	Name            string `json:"name,omitempty"`
	ResourceVersion string `json:"resourceVersion,omitempty"`
}

// open sends a request about the ConfigMaps of the namespace; suffix is what follows ".../configmaps".
func (b *backend) open(ctx context.Context, method, suffix, contentType string, body []byte) (*http.Response, error) {
	api, token, client := b.api, b.token, b.client
	if api == "" {
		var err error
		if api, token, client, err = b.cluster(); err != nil {
			return nil, err
		}
	}
	if client == nil {
		client = http.DefaultClient
	}
	namespace := b.namespace
	if namespace == "" {
		var err error
		if namespace, err = read("namespace"); err != nil {
			return nil, fmt.Errorf("the namespace (see WithNamespace): %w", err)
		}
	}
	u := strings.TrimRight(api, "/") + "/api/v1/namespaces/" + url.PathEscape(namespace) + "/configmaps" + suffix
	req, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ask Kubernetes: %w", err)
	}
	return res, nil
}

func (b *backend) do(ctx context.Context, method, suffix, contentType string, body []byte) (status int, answer []byte, err error) {
	res, err := b.open(ctx, method, suffix, contentType, body)
	if err != nil {
		return 0, nil, err
	}
	defer func() {
		if e := res.Body.Close(); e != nil && err == nil {
			err = e
		}
	}()
	answer, err = io.ReadAll(res.Body)
	return res.StatusCode, answer, err
}

func failure(status int, answer []byte) error {
	return fmt.Errorf("Kubernetes answers %d: %s", status, strings.TrimSpace(string(answer)))
}

func (b *backend) Get(ctx context.Context) ([]byte, string, error) {
	status, answer, err := b.do(ctx, http.MethodGet, "/"+url.PathEscape(b.name), "", nil)
	if err != nil || status == http.StatusNotFound {
		return nil, "", err
	}
	if status != http.StatusOK {
		return nil, "", failure(status, answer)
	}
	var m configMap
	if err := json.Unmarshal(answer, &m); err != nil {
		return nil, "", fmt.Errorf("read the answer of Kubernetes: %w", err)
	}
	var data []byte
	if value, ok := m.Data[b.key]; ok {
		data = []byte(value)
	}
	return data, m.Metadata.ResourceVersion, nil
}

// Put makes the ConfigMap, or patches the one entry of it; either fails if somebody else was first.
func (b *backend) Put(ctx context.Context, data []byte, version string) error {
	m := configMap{Metadata: metadata{ResourceVersion: version}, Data: map[string]string{b.key: string(data)}}
	method, suffix, contentType := http.MethodPatch, "/"+url.PathEscape(b.name), "application/merge-patch+json"
	if version == "" {
		m.APIVersion, m.Kind, m.Metadata.Name = "v1", "ConfigMap", b.name
		method, suffix, contentType = http.MethodPost, "", "application/json"
	}
	body, err := json.Marshal(m)
	if err != nil {
		return err
	}
	status, answer, err := b.do(ctx, method, suffix, contentType, body)
	if err != nil {
		return err
	}
	switch status {
	case http.StatusOK, http.StatusCreated:
		return nil
	case http.StatusConflict:
		return kv.ErrChanged
	case http.StatusNotFound:
		if version != "" {
			return kv.ErrChanged // deleted meanwhile
		}
	}
	return failure(status, answer)
}

// Listen follows the watch of the ConfigMap; the API ends one now and then, and the next one starts.
func (b *backend) Listen(ctx context.Context, ready, changed func()) error {
	for {
		if err := b.watch(ctx, ready, changed); err != nil {
			return err
		}
	}
}

func (b *backend) watch(ctx context.Context, ready, changed func()) (err error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	query := url.Values{"watch": {"1"}, "fieldSelector": {"metadata.name=" + b.name}}
	res, err := b.open(ctx, http.MethodGet, "?"+query.Encode(), "", nil)
	if err != nil {
		return err
	}
	defer func() {
		if e := res.Body.Close(); e != nil && err == nil {
			err = e
		}
	}()
	if res.StatusCode != http.StatusOK {
		answer, err := io.ReadAll(res.Body)
		if err != nil {
			return err
		}
		return failure(res.StatusCode, answer)
	}
	ready()
	events := json.NewDecoder(res.Body)
	for {
		var event struct {
			Type string `json:"type"`
		}
		if err := events.Decode(&event); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return fmt.Errorf("read the watch: %w", err)
		}
		if event.Type == "ERROR" {
			return errors.New("the watch gives an error")
		}
		changed()
	}
}

func (b *backend) cluster() (api, token string, client *http.Client, err error) {
	host, port := os.Getenv("KUBERNETES_SERVICE_HOST"), os.Getenv("KUBERNETES_SERVICE_PORT")
	if host == "" || port == "" {
		return "", "", nil, errors.New("not in a Kubernetes cluster: see WithAPI")
	}
	secret, err := read("token") // read every time: it is replaced now and then
	if err != nil {
		return "", "", nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.inside == nil {
		ca, err := read("ca.crt")
		if err != nil {
			return "", "", nil, err
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM([]byte(ca)) {
			return "", "", nil, errors.New("no certificate in ca.crt of the service account")
		}
		b.inside = &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}}
	}
	return "https://" + net.JoinHostPort(host, port), secret, b.inside, nil
}

func read(name string) (string, error) {
	data, err := os.ReadFile(filepath.Join(account, name))
	return strings.TrimSpace(string(data)), err
}
