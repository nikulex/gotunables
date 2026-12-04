package etcd

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/nikulex/gotunables/internal/kv/kvtest"
	clientv3 "go.etcd.io/etcd/client/v3"
)

// Runs against a real etcd: TUNABLES_ETCD=127.0.0.1:2379 go test ./...
func TestStore(t *testing.T) {
	address := os.Getenv("TUNABLES_ETCD")
	if address == "" {
		t.Skip("TUNABLES_ETCD is not set")
	}
	client, err := clientv3.New(clientv3.Config{Endpoints: []string{address}, DialTimeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Error(err)
		}
	})
	kvtest.Run(t, func(t *testing.T) kvtest.Open {
		key := fmt.Sprintf("/tunables-test/%d", time.Now().UnixNano())
		return func() kvtest.Store { return New(client, key) }
	})
}
