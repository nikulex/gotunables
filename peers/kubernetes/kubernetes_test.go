package kubernetes

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

const answer = `{"items":[
 {"addressType":"IPv4","ports":[{"name":"http","port":9000},{"name":"metrics","port":9100}],"endpoints":[
  {"addresses":["10.1.0.2"],"conditions":{"ready":true}},
  {"addresses":["10.1.0.3"],"conditions":{"ready":false}},
  {"addresses":["10.1.0.1"],"conditions":{}}]},
 {"addressType":"IPv6","ports":[{"name":"http","port":9000}],"endpoints":[{"addresses":["fd00::1"]}]}]}`

func TestDiscovery(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/apis/discovery.k8s.io/v1/namespaces/prod/endpointslices" || r.URL.Query().Get("labelSelector") != "kubernetes.io/service-name=shop" {
			t.Errorf("asked %s", r.URL)
		}
		if r.Header.Get("Authorization") != "Bearer secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if _, err := w.Write([]byte(answer)); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	ask := func(token string, opts ...Option) ([]string, error) {
		return Discovery("shop", append(opts, WithNamespace("prod"), WithAPI(server.URL, token, server.Client()))...).Peers(context.Background())
	}
	got, err := ask("secret", WithPort("http"), WithPath("/tunables"))
	want := []string{"http://10.1.0.1:9000/tunables", "http://10.1.0.2:9000/tunables", "http://[fd00::1]:9000/tunables"}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %v, %v", got, err)
	}
	if _, err := ask("secret"); err == nil || !strings.Contains(err.Error(), "name one") {
		t.Fatalf("several ports, none named: %v", err)
	}
	if _, err := ask("wrong", WithPort("http")); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("a wrong token: %v", err)
	}
}
