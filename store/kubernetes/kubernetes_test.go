package kubernetes

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/nikulex/gotunables/internal/kv/kvtest"
)

// Runs against a real cluster: TUNABLES_KUBE_API=https://host:6443, _TOKEN and _CA (a file), in the namespace
// default, go test ./...
func TestStore(t *testing.T) {
	api := os.Getenv("TUNABLES_KUBE_API")
	if api == "" {
		t.Skip("TUNABLES_KUBE_API is not set")
	}
	ca, err := os.ReadFile(os.Getenv("TUNABLES_KUBE_CA"))
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca) {
		t.Fatal("no certificate in TUNABLES_KUBE_CA")
	}
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}}
	kvtest.Run(t, func(t *testing.T) kvtest.Open {
		name := fmt.Sprintf("tunables-test-%d", time.Now().UnixNano())
		return func() kvtest.Store {
			return New(name, WithNamespace("default"), WithAPI(api, os.Getenv("TUNABLES_KUBE_TOKEN"), client))
		}
	})
}
