// Package cluster is a test bed: instances of one app, each with its own Tunables and API on its own address, which are
// started and stopped, changed over the API of one and checked in all of them.
package cluster

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nikulex/gotunables"
)

const (
	// Token is the one the API of every instance asks for.
	Token = "cluster-token"
	// wait is how long a change may take to reach every instance.
	wait = 5 * time.Second
)

// Targeting is whom the feature of the test app is on for.
type Targeting struct {
	User tunables.Rule[uint] `json:"user"`
}

// Config is the settings of the test app.
type Config struct {
	Title    string                      `json:"title" tune:"default:shop"`
	Limit    int                         `json:"limit" tune:"default:10; min:0; max:1000"`
	Open     bool                        `json:"open" tune:"default:true"`
	Admins   tunables.Set[uint]          `json:"admins"`
	Origins  []string                    `json:"origins" tune:"default:a,b"`
	Checkout tunables.Feature[Targeting] `json:"checkout"`
}

// Instance is one running copy of the app.
type Instance struct {
	Name string
	URL  string // of the API of its settings
	Live *tunables.Tunables[Config]

	server *httptest.Server
}

// Cluster is the instances that run, and where they are: what a service discovery would tell.
type Cluster struct {
	t     testing.TB
	store func(c *Cluster, name, url string) tunables.Store

	mu      sync.Mutex
	running []*Instance
}

// New returns a cluster with nothing running. store makes the Store of an instance that is about to start.
func New(t testing.TB, store func(c *Cluster, name, url string) tunables.Store) *Cluster {
	c := &Cluster{t: t, store: store}
	t.Cleanup(func() {
		for _, i := range c.Instances() {
			c.Stop(i)
		}
	})
	return c
}

// URLs is where the running instances are.
func (c *Cluster) URLs() []string {
	var out []string
	for _, i := range c.Instances() {
		out = append(out, i.URL)
	}
	return out
}

// Instances is the running ones, in the order they started.
func (c *Cluster) Instances() []*Instance {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.running)
}

// Boot starts one more instance under a name; the same name again is the same instance started anew.
func (c *Cluster) Boot(name string) *Instance {
	c.t.Helper()
	server := httptest.NewUnstartedServer(nil) // the address is known before the app starts
	url := "http://" + server.Listener.Addr().String()
	live, err := tunables.New(Config{}, tunables.WithName("cluster"), tunables.WithToken(Token),
		tunables.WithStore(c.store(c, name, url)))
	if err != nil {
		server.Close()
		c.t.Fatalf("boot %s: %v", name, err)
	}
	server.Config.Handler = live.Handler()
	server.Start()
	i := &Instance{Name: name, URL: url, Live: live, server: server}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.running = append(c.running, i)
	return i
}

// Stop shuts an instance down.
func (c *Cluster) Stop(i *Instance) {
	c.mu.Lock()
	c.running = slices.DeleteFunc(c.running, func(x *Instance) bool { return x == i })
	c.mu.Unlock()
	i.server.Close()
	i.Live.Close()
}

// Put changes a setting through the API of one instance.
func (c *Cluster) Put(i *Instance, key string, value any) {
	c.t.Helper()
	if err := c.change(i, http.MethodPut, key, map[string]any{"value": value}); err != nil {
		c.t.Fatal(err)
	}
}

// TryPut is Put for a goroutine that is not the one of the test.
func (c *Cluster) TryPut(i *Instance, key string, value any) error {
	return c.change(i, http.MethodPut, key, map[string]any{"value": value})
}

// Reset puts a setting back to its default through the API of one instance.
func (c *Cluster) Reset(i *Instance, key string) {
	c.t.Helper()
	if err := c.change(i, http.MethodDelete, key, nil); err != nil {
		c.t.Fatal(err)
	}
}

func (c *Cluster) change(i *Instance, method, key string, body any) error {
	var b []byte
	if body != nil {
		var err error
		if b, err = json.Marshal(body); err != nil {
			return err
		}
	}
	_, err := call(method, i.URL+"/values/"+key, b)
	return err
}

func call(method, url string, body []byte) (out []byte, err error) {
	req, err := http.NewRequest(method, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+Token)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() {
		if cerr := res.Body.Close(); err == nil {
			err = cerr
		}
	}()
	if out, err = io.ReadAll(res.Body); err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s %s: %s: %s", method, url, res.Status, strings.TrimSpace(string(out)))
	}
	return out, nil
}

// Value is a setting as the API of an instance tells it, as compact JSON. The groups of a feature are under their key.
func (c *Cluster) Value(i *Instance, key string) (string, error) {
	body, err := call(http.MethodGet, i.URL+"/schema", nil)
	if err != nil {
		return "", err
	}
	type entry struct {
		Key    string          `json:"key"`
		Value  json.RawMessage `json:"value"`
		Groups json.RawMessage `json:"groups"`
	}
	var schema struct {
		Fields    []entry `json:"fields"`
		GroupSets []entry `json:"groupSets"`
	}
	if err := json.Unmarshal(body, &schema); err != nil {
		return "", err
	}
	for _, e := range append(schema.Fields, schema.GroupSets...) {
		if e.Key != key {
			continue
		}
		raw := e.Value
		if raw == nil {
			raw = e.Groups
		}
		var compact bytes.Buffer
		if err := json.Compact(&compact, raw); err != nil {
			return "", err
		}
		return compact.String(), nil
	}
	return "", fmt.Errorf("no setting %q", key)
}

// Eventually waits until check is happy.
func (c *Cluster) Eventually(check func() error) {
	c.t.Helper()
	deadline := time.Now().Add(wait)
	for {
		err := check()
		if err == nil {
			return
		}
		if time.Now().After(deadline) {
			c.t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Everywhere waits until the API of every running instance tells this value (JSON) of a setting.
func (c *Cluster) Everywhere(key, want string) {
	c.t.Helper()
	c.Eventually(func() error {
		for _, i := range c.Instances() {
			got, err := c.Value(i, key)
			if err != nil {
				return fmt.Errorf("%s: %w", i.Name, err)
			}
			if got != want {
				return fmt.Errorf("%s: %s is %s, want %s", i.Name, key, got, want)
			}
		}
		return nil
	})
}
