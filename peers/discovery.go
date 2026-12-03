package peers

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"slices"
)

// Discovery tells where the instances are: the base URLs of their tunables handlers ("http://10.0.0.2:9090", or
// with the path it is mounted under). It is asked every time, so the list may change. The instance that asks may
// be in it.
type Discovery interface {
	Peers(ctx context.Context) ([]string, error)
}

// DiscoveryFunc is a Discovery made of a function: ask Consul, etcd, the API of an orchestrator.
type DiscoveryFunc func(ctx context.Context) ([]string, error)

// Peers calls the function.
func (f DiscoveryFunc) Peers(ctx context.Context) ([]string, error) { return f(ctx) }

// Static is a fixed list of instances.
func Static(urls ...string) Discovery {
	list := slices.Clone(urls)
	return DiscoveryFunc(func(context.Context) ([]string, error) { return list, nil })
}

// DNS finds the instances behind one name that resolves to the address of each, as a headless service of
// Kubernetes or a service of Docker Compose does: DNS("http://shop-headless:9090/tunables").
func DNS(base string) Discovery {
	return DiscoveryFunc(func(ctx context.Context) ([]string, error) {
		u, err := url.Parse(base)
		if err != nil {
			return nil, err
		}
		hosts, err := net.DefaultResolver.LookupHost(ctx, u.Hostname())
		if err != nil {
			return nil, fmt.Errorf("look up %s: %w", u.Hostname(), err)
		}
		out := make([]string, len(hosts))
		for i, h := range hosts {
			one := *u
			if one.Host = h; u.Port() != "" {
				one.Host = net.JoinHostPort(h, u.Port())
			} else if net.ParseIP(h).To4() == nil {
				one.Host = "[" + h + "]"
			}
			out[i] = one.String()
		}
		return out, nil
	})
}
