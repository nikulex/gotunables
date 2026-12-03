package peers

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nikulex/gotunables"
	"github.com/nikulex/gotunables/internal/cluster"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil)) // instances that are not there are expected

// found is a service discovery that knows every instance that runs.
func found(c *cluster.Cluster) Discovery {
	return DiscoveryFunc(func(context.Context) ([]string, error) { return c.URLs(), nil })
}

func fresh(opts ...Option) func(*testing.T) *cluster.Cluster {
	return func(t *testing.T) *cluster.Cluster {
		return cluster.New(t, func(c *cluster.Cluster, _, _ string) tunables.Store {
			return New(found(c), append([]Option{WithToken(cluster.Token), WithLogger(quiet), WithInterval(50 * time.Millisecond)}, opts...)...)
		})
	}
}

func TestInstances(t *testing.T) { cluster.Run(t, fresh()) }

// With the exchange on a timer out of the way, a change has to be sent as it is made.
func TestAChangeIsSentAtOnce(t *testing.T) {
	c := fresh(WithInterval(time.Hour))(t)
	a, _, _ := c.Boot("a"), c.Boot("b"), c.Boot("c")
	c.Put(a, "limit", 3)
	c.Everywhere("limit", "3")
}

// Instances cut off from each other change different settings, and both are kept when they meet again.
func TestAfterAPartition(t *testing.T) {
	var cut atomic.Bool
	c := cluster.New(t, func(c *cluster.Cluster, _, self string) tunables.Store {
		return New(DiscoveryFunc(func(context.Context) ([]string, error) {
			if cut.Load() {
				return []string{self}, nil
			}
			return c.URLs(), nil
		}), WithToken(cluster.Token), WithLogger(quiet), WithInterval(20*time.Millisecond))
	})
	a, b := c.Boot("a"), c.Boot("b")
	c.Put(a, "title", "both")
	c.Everywhere("title", `"both"`)

	cut.Store(true)
	time.Sleep(100 * time.Millisecond) // the exchanges under way are over
	c.Put(a, "limit", 1)
	c.Put(a, "title", "earlier")
	c.Put(b, "open", false)
	c.Put(b, "title", "later")
	if got := b.Live.Get().Limit; got != 10 {
		t.Fatalf("cut off, b still got limit %d", got)
	}

	cut.Store(false)
	c.Everywhere("limit", "1")
	c.Everywhere("open", "false")
	c.Everywhere("title", `"later"`)
}

func TestTheFileKeepsTheSettingsWhenAllRestart(t *testing.T) {
	dir := t.TempDir()
	c := cluster.New(t, func(c *cluster.Cluster, name, _ string) tunables.Store {
		return New(found(c), WithToken(cluster.Token), WithLogger(quiet), WithFile(filepath.Join(dir, name+".json")))
	})
	a, b := c.Boot("a"), c.Boot("b")
	c.Put(a, "limit", 77)
	c.Everywhere("limit", "77")
	c.Stop(a)
	c.Put(b, "title", "while a is down")
	c.Stop(b)

	a = c.Boot("a") // the one that missed the last change, first and alone
	if s := a.Live.Get(); s.Limit != 77 || s.Title != "shop" {
		t.Fatalf("from its own file: %+v", s)
	}
	c.Boot("b")
	c.Everywhere("title", `"while a is down"`)
	c.Everywhere("limit", "77")
}

func TestSyncNeedsTheToken(t *testing.T) {
	c := fresh()(t)
	a := c.Boot("a")
	for token, want := range map[string]int{"": http.StatusUnauthorized, "wrong": http.StatusUnauthorized, cluster.Token: http.StatusOK} {
		req, err := http.NewRequest(http.MethodPost, a.URL+"/sync", strings.NewReader(`{"entries":{}}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if err := res.Body.Close(); err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != want {
			t.Errorf("token %q: %s, want %d", token, res.Status, want)
		}
	}
}

func TestDiscoveryByDNS(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	_, port, _ := strings.Cut(strings.TrimPrefix(server.URL, "http://"), ":")
	urls, err := DNS("http://localhost:" + port + "/tunables").Peers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(urls, "http://127.0.0.1:"+port+"/tunables") {
		t.Errorf("localhost resolved to %v", urls)
	}
}
