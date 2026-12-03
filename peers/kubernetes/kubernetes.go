// Package kubernetes finds the instances of an app by the EndpointSlices of its Service, for peers and hub:
//
//	store := peers.New(kubernetes.Discovery("shop", kubernetes.WithPath("/tunables")))
//
// Inside a cluster nothing more is needed than the right to list endpointslices (discovery.k8s.io) in the namespace.
// Only the endpoints that are ready are given. For a headless Service peers.DNS does the same without that right.
package kubernetes

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nikulex/gotunables/peers"
)

// where a pod finds what it asks the API with
const account = "/var/run/secrets/kubernetes.io/serviceaccount"

const timeout = 3 * time.Second

type options struct {
	namespace, port, scheme, path string
	api, token                    string
	client                        *http.Client
}

// Option configures Discovery.
type Option func(*options)

// WithNamespace is that of the Service (default: that of the pod).
func WithNamespace(namespace string) Option { return func(o *options) { o.namespace = namespace } }

// WithPort names the port of the Service the instances are asked on; needed when it has several.
func WithPort(name string) Option { return func(o *options) { o.port = name } }

// WithPath is where the tunables handler of an instance is mounted ("/tunables"; default: at the root).
func WithPath(path string) Option { return func(o *options) { o.path = path } }

// WithScheme is how the instances are asked: "http" (default) or "https".
func WithScheme(scheme string) Option { return func(o *options) { o.scheme = scheme } }

// WithAPI asks an API from outside the cluster: its address, a bearer token and a client that trusts its
// certificate (nil: the default one).
func WithAPI(address, token string, client *http.Client) Option {
	return func(o *options) { o.api, o.token, o.client = address, token, client }
}

type slice struct {
	AddressType string `json:"addressType"`
	Ports       []struct {
		Name string `json:"name"`
		Port int    `json:"port"`
	} `json:"ports"`
	Endpoints []struct {
		Addresses  []string `json:"addresses"`
		Conditions struct {
			Ready *bool `json:"ready"` // not said means ready
		} `json:"conditions"`
	} `json:"endpoints"`
}

// Discovery asks the API of Kubernetes for the endpoints of the service, every time.
func Discovery(service string, opts ...Option) peers.Discovery {
	o := options{scheme: "http"}
	for _, opt := range opts {
		opt(&o)
	}
	var mu sync.Mutex
	var inside *http.Client // trusts the certificate of the cluster; made once
	cluster := func() (api, token string, client *http.Client, err error) {
		host, port := os.Getenv("KUBERNETES_SERVICE_HOST"), os.Getenv("KUBERNETES_SERVICE_PORT")
		if host == "" || port == "" {
			return "", "", nil, errors.New("not in a Kubernetes cluster: see WithAPI")
		}
		secret, err := read("token") // read every time: it is replaced now and then
		if err != nil {
			return "", "", nil, err
		}
		mu.Lock()
		defer mu.Unlock()
		if inside == nil {
			ca, err := read("ca.crt")
			if err != nil {
				return "", "", nil, err
			}
			pool := x509.NewCertPool()
			if !pool.AppendCertsFromPEM([]byte(ca)) {
				return "", "", nil, errors.New("no certificate in ca.crt of the service account")
			}
			transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}
			inside = &http.Client{Timeout: timeout, Transport: transport}
		}
		return "https://" + net.JoinHostPort(host, port), secret, inside, nil
	}
	return peers.DiscoveryFunc(func(ctx context.Context) (urls []string, err error) {
		api, token, client := o.api, o.token, o.client
		if api == "" {
			if api, token, client, err = cluster(); err != nil {
				return nil, err
			}
		}
		if client == nil {
			client = &http.Client{Timeout: timeout}
		}
		namespace := o.namespace
		if namespace == "" {
			if namespace, err = read("namespace"); err != nil {
				return nil, fmt.Errorf("the namespace (see WithNamespace): %w", err)
			}
		}
		ask := strings.TrimRight(api, "/") + "/apis/discovery.k8s.io/v1/namespaces/" + url.PathEscape(namespace) +
			"/endpointslices?" + url.Values{"labelSelector": {"kubernetes.io/service-name=" + service}}.Encode()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, ask, nil)
		if err != nil {
			return nil, err
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("ask Kubernetes: %w", err)
		}
		defer func() {
			if e := res.Body.Close(); e != nil && err == nil {
				err = e
			}
		}()
		if res.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("Kubernetes answers %s", res.Status)
		}
		var list struct {
			Items []slice `json:"items"`
		}
		if err := json.NewDecoder(res.Body).Decode(&list); err != nil {
			return nil, fmt.Errorf("read the answer of Kubernetes: %w", err)
		}
		return o.urls(service, list.Items)
	})
}

func (o *options) urls(service string, found []slice) ([]string, error) {
	var urls []string
	for _, s := range found {
		if s.AddressType == "FQDN" || len(s.Endpoints) == 0 {
			continue
		}
		port := 0
		for _, p := range s.Ports {
			if o.port == "" && len(s.Ports) == 1 || o.port != "" && p.Name == o.port {
				port = p.Port
			}
		}
		if port == 0 {
			return nil, fmt.Errorf("the port of %s: it has %d, name one of them (see WithPort)", service, len(s.Ports))
		}
		for _, e := range s.Endpoints {
			if e.Conditions.Ready != nil && !*e.Conditions.Ready || len(e.Addresses) == 0 {
				continue
			}
			u := url.URL{Scheme: o.scheme, Host: net.JoinHostPort(e.Addresses[0], strconv.Itoa(port)), Path: o.path}
			urls = append(urls, u.String())
		}
	}
	slices.Sort(urls)
	return slices.Compact(urls), nil
}

func read(name string) (string, error) {
	data, err := os.ReadFile(filepath.Join(account, name))
	return strings.TrimSpace(string(data)), err
}
