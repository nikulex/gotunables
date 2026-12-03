// Package consul finds the instances of an app in the catalog of Consul, for peers and hub:
//
//	store := peers.New(consul.Discovery("http://127.0.0.1:8500", "shop", consul.WithPath("/tunables")))
//
// Only the instances whose health checks pass are given. The address of one is that of its service, else of its node.
package consul

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nikulex/gotunables/peers"
)

type options struct {
	scheme, path, token, tag string
	client                   *http.Client
}

// Option configures Discovery.
type Option func(*options)

// WithPath is where the tunables handler of an instance is mounted ("/tunables"; default: at the root).
func WithPath(path string) Option { return func(o *options) { o.path = path } }

// WithScheme is how the instances are asked: "http" (default) or "https".
func WithScheme(scheme string) Option { return func(o *options) { o.scheme = scheme } }

// WithToken is the ACL token Consul is asked with.
func WithToken(token string) Option { return func(o *options) { o.token = token } }

// WithTag gives only the instances with this tag.
func WithTag(tag string) Option { return func(o *options) { o.tag = tag } }

// WithClient asks Consul with this client (default: one with a timeout of 3 seconds).
func WithClient(c *http.Client) Option { return func(o *options) { o.client = c } }

// Discovery asks the Consul at address ("http://127.0.0.1:8500") for the instances of the service, every time.
func Discovery(address, service string, opts ...Option) peers.Discovery {
	o := options{scheme: "http", client: &http.Client{Timeout: 3 * time.Second}}
	for _, opt := range opts {
		opt(&o)
	}
	query := url.Values{"passing": {"true"}}
	if o.tag != "" {
		query.Set("tag", o.tag)
	}
	ask := strings.TrimRight(address, "/") + "/v1/health/service/" + url.PathEscape(service) + "?" + query.Encode()
	return peers.DiscoveryFunc(func(ctx context.Context) (urls []string, err error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, ask, nil)
		if err != nil {
			return nil, err
		}
		if o.token != "" {
			req.Header.Set("X-Consul-Token", o.token)
		}
		res, err := o.client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("ask Consul: %w", err)
		}
		defer func() {
			if e := res.Body.Close(); e != nil && err == nil {
				err = e
			}
		}()
		if res.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("Consul answers %s", res.Status)
		}
		var found []struct {
			Node    struct{ Address string }
			Service struct {
				Address string
				Port    int
			}
		}
		if err := json.NewDecoder(res.Body).Decode(&found); err != nil {
			return nil, fmt.Errorf("read the answer of Consul: %w", err)
		}
		for _, f := range found {
			host := f.Service.Address
			if host == "" {
				host = f.Node.Address
			}
			if host == "" || f.Service.Port == 0 {
				return nil, fmt.Errorf("an instance of %s in Consul has no address or port", service)
			}
			u := url.URL{Scheme: o.scheme, Host: net.JoinHostPort(host, strconv.Itoa(f.Service.Port)), Path: o.path}
			urls = append(urls, u.String())
		}
		slices.Sort(urls)
		return slices.Compact(urls), nil
	})
}
