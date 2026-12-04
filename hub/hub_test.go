package hub

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nikulex/gotunables"
	"github.com/nikulex/gotunables/internal/cluster"
	"github.com/nikulex/gotunables/peers"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// a cluster, and a hub in front of it that finds its instances (and one address where nothing listens)
func start(t *testing.T, appToken string, opts ...Option) (*cluster.Cluster, string) {
	found := func(c *cluster.Cluster) peers.DiscoveryFunc {
		return func(context.Context) ([]string, error) { return c.URLs(), nil }
	}
	c := cluster.New(t, func(c *cluster.Cluster, _, _ string) tunables.Store {
		return peers.New(found(c), peers.WithToken(cluster.Token), peers.WithLogger(quiet), peers.WithInterval(50*time.Millisecond))
	})
	h, err := New([]App{{Name: "shop", Token: appToken, Instances: peers.DiscoveryFunc(func(context.Context) ([]string, error) {
		return append([]string{"http://127.0.0.1:1"}, c.URLs()...), nil
	})}}, append(opts, WithPage([]byte("<title>tunables</title>")), WithLogger(quiet))...)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.StripPrefix("/hub", h))
	t.Cleanup(server.Close)
	return c, server.URL + "/hub"
}

func ask(t *testing.T, method, url, body string, headers ...string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if err := res.Body.Close(); err != nil {
		t.Fatal(err)
	}
	return res, string(b)
}

func want(t *testing.T, status int, res *http.Response, body string) {
	t.Helper()
	if res.StatusCode != status {
		t.Fatalf("%s %s: %s %s, want %d", res.Request.Method, res.Request.URL, res.Status, body, status)
	}
}

func TestAChangeThroughTheHubReachesEveryInstance(t *testing.T) {
	c, url := start(t, cluster.Token)
	a, b := c.Boot("a"), c.Boot("b")

	res, body := ask(t, http.MethodPut, url+"/shop/values/limit", `{"value": 42}`)
	want(t, http.StatusOK, res, body)
	c.Everywhere("limit", "42")

	res, body = ask(t, http.MethodGet, url+"/shop/schema", "")
	want(t, http.StatusOK, res, body)
	res, body = ask(t, http.MethodGet, url+"/shop/schema", "", "If-None-Match", res.Header.Get("ETag"))
	want(t, http.StatusNotModified, res, body) // the same instance is asked again

	// the instances go one by one: the hub turns to the one that runs
	c.Stop(a)
	res, body = ask(t, http.MethodPut, url+"/shop/values/limit", `{"value": 43}`)
	want(t, http.StatusOK, res, body)
	c.Boot("a")
	c.Stop(b)
	res, body = ask(t, http.MethodDelete, url+"/shop/values/limit", "")
	want(t, http.StatusOK, res, body)
	c.Everywhere("limit", "10")

	res, body = ask(t, http.MethodPut, url+"/shop/values/limit", `{"value": 5000}`) // the app checks, not the hub
	want(t, http.StatusBadRequest, res, body)

	c.Stop(c.Instances()[0])
	res, body = ask(t, http.MethodGet, url+"/shop/schema", "")
	want(t, http.StatusBadGateway, res, body)
}

func TestThePageAndWhatDoesNotGoThrough(t *testing.T) {
	c, url := start(t, cluster.Token)
	c.Boot("a")
	res, body := ask(t, http.MethodGet, url+"/", "")
	want(t, http.StatusFound, res, body)
	if got := res.Header.Get("Location"); got != "shop/" {
		t.Errorf("the only app is opened: Location %q", got)
	}
	res, body = ask(t, http.MethodGet, url+"/shop/", "")
	want(t, http.StatusOK, res, body)
	if !strings.Contains(body, "<title>tunables</title>") {
		t.Error("not the page")
	}
	res, body = ask(t, http.MethodPost, url+"/shop/sync", `{"entries":{}}`)
	want(t, http.StatusNotFound, res, body)
	res, body = ask(t, http.MethodGet, url+"/other/schema", "")
	want(t, http.StatusNotFound, res, body)
	res, body = ask(t, http.MethodPut, url+"/shop/values/limit", `{"value": 1}`, "Origin", "https://evil.example")
	want(t, http.StatusForbidden, res, body)
}

func TestTheTokens(t *testing.T) {
	c, url := start(t, cluster.Token, WithToken("people"))
	c.Boot("a")
	for token, status := range map[string]int{"": 401, cluster.Token: 401, "people": 200} {
		res, body := ask(t, http.MethodGet, url+"/shop/schema", "", "Authorization", "Bearer "+token)
		want(t, status, res, body)
	}
	c, url = start(t, "not the one of the app")
	c.Boot("a")
	res, body := ask(t, http.MethodGet, url+"/shop/schema", "")
	want(t, http.StatusBadGateway, res, body)
}

func TestAppsAreChecked(t *testing.T) {
	d := peers.Static()
	for _, apps := range [][]App{{{Name: "a/b", Instances: d}}, {{Name: "a"}}, {{Name: "a", Instances: d}, {Name: "a", Instances: d}}} {
		if _, err := New(apps); err == nil {
			t.Errorf("%+v is accepted", apps)
		}
	}
}
