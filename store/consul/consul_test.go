package consul

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/nikulex/gotunables/internal/kv/kvtest"
)

// Runs against a real Consul: TUNABLES_CONSUL=http://127.0.0.1:8500 (and TUNABLES_CONSUL_TOKEN) go test ./...
func TestStore(t *testing.T) {
	address := os.Getenv("TUNABLES_CONSUL")
	if address == "" {
		t.Skip("TUNABLES_CONSUL is not set")
	}
	kvtest.Run(t, func(t *testing.T) kvtest.Open {
		key := fmt.Sprintf("tunables-test/%d", time.Now().UnixNano())
		return func() kvtest.Store { return New(address, key, WithToken(os.Getenv("TUNABLES_CONSUL_TOKEN"))) }
	})
}
