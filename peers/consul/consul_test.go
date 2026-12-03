package consul

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestDiscovery(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/health/service/shop" || r.URL.Query().Get("passing") != "true" || r.URL.Query().Get("tag") != "blue" {
			t.Errorf("asked %s", r.URL)
		}
		if r.Header.Get("X-Consul-Token") != "acl" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if _, err := w.Write([]byte(`[{"Node":{"Address":"10.0.0.9"},"Service":{"Address":"","Port":9001}},
			{"Node":{"Address":"10.0.0.9"},"Service":{"Address":"10.0.0.1","Port":9000}},
			{"Node":{"Address":"x"},"Service":{"Address":"fd00::1","Port":9000}}]`)); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	got, err := Discovery(server.URL, "shop", WithToken("acl"), WithTag("blue"), WithPath("/tunables")).Peers(context.Background())
	want := []string{"http://10.0.0.1:9000/tunables", "http://10.0.0.9:9001/tunables", "http://[fd00::1]:9000/tunables"}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %v, %v", got, err)
	}
	if _, err := Discovery(server.URL, "shop", WithTag("blue")).Peers(context.Background()); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("without the token: %v", err)
	}
}

// against a real Consul: TUNABLES_CONSUL, TUNABLES_CONSUL_TOKEN, TUNABLES_CONSUL_WANT (the URLs of the service "shop")
func TestRealConsul(t *testing.T) {
	address := os.Getenv("TUNABLES_CONSUL")
	if address == "" {
		t.Skip("TUNABLES_CONSUL is not set")
	}
	got, err := Discovery(address, "shop", WithToken(os.Getenv("TUNABLES_CONSUL_TOKEN")), WithPath("/tunables")).Peers(context.Background())
	if want := strings.Fields(os.Getenv("TUNABLES_CONSUL_WANT")); err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %v, %v; want %v", got, err, want)
	}
}
