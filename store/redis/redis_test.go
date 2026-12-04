package redis

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/nikulex/gotunables/internal/kv/kvtest"
	goredis "github.com/redis/go-redis/v9"
)

// Runs against a real Redis or Valkey: TUNABLES_REDIS=127.0.0.1:6379 go test ./...
func TestStore(t *testing.T) {
	address := os.Getenv("TUNABLES_REDIS")
	if address == "" {
		t.Skip("TUNABLES_REDIS is not set")
	}
	client := goredis.NewClient(&goredis.Options{Addr: address})
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Error(err)
		}
	})
	kvtest.Run(t, func(t *testing.T) kvtest.Open {
		key := fmt.Sprintf("tunables-test-%d", time.Now().UnixNano())
		t.Cleanup(func() {
			if err := client.Del(t.Context(), key).Err(); err != nil && t.Context().Err() == nil {
				t.Error(err)
			}
		})
		return func() kvtest.Store { return New(client, key) }
	})
}
