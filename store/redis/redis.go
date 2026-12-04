// Package redis keeps gotunables settings in a key of Redis or Valkey and syncs running instances instantly with
// pub/sub.
//
//	client := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:6379"}) // github.com/redis/go-redis/v9
//	t, err := tunables.New(Config{}, tunables.WithStore(redis.New(client, "shop:settings")))
//	defer t.Close()
//
// The server has to keep its data: see README.md.
package redis

import (
	"context"
	"errors"
	"fmt"

	"github.com/nikulex/gotunables/internal/kv"
	goredis "github.com/redis/go-redis/v9"
)

// Store implements tunables.Store, tunables.Watcher and tunables.Updater.
type Store struct{ *kv.Store }

// Option configures New.
type Option func(*kv.Config)

// WithCodec writes the settings in another form than JSON, e.g. yaml.Marshal and yaml.Unmarshal.
func WithCodec(marshal func(any) ([]byte, error), unmarshal func([]byte, any) error) Option {
	return func(c *kv.Config) { c.Marshal, c.Unmarshal = marshal, unmarshal }
}

// New returns a Store that keeps the settings under the key. Instances with the same key sync with each other.
func New(client goredis.UniversalClient, key string, opts ...Option) *Store {
	config := kv.Defaults()
	for _, opt := range opts {
		opt(&config)
	}
	return &Store{kv.New("redis "+key, backend{client, key}, config)}
}

type backend struct {
	client goredis.UniversalClient
	key    string
}

// put writes the value if it is still the one expected (empty: there is none), and tells the others. The value is its
// own version.
var put = goredis.NewScript(`
local now = redis.call('GET', KEYS[1])
if (now or '') ~= ARGV[1] then return 0 end
redis.call('SET', KEYS[1], ARGV[2])
redis.call('PUBLISH', KEYS[1], '')
return 1`)

func (b backend) Get(ctx context.Context) ([]byte, string, error) {
	value, err := b.client.Get(ctx, b.key).Result()
	if errors.Is(err, goredis.Nil) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	return []byte(value), value, nil
}

func (b backend) Put(ctx context.Context, data []byte, version string) error {
	written, err := put.Run(ctx, b.client, []string{b.key}, version, data).Int()
	if err != nil {
		return err
	}
	if written == 0 {
		return kv.ErrChanged
	}
	return nil
}

func (b backend) Listen(ctx context.Context, ready, changed func()) (err error) {
	sub := b.client.Subscribe(ctx, b.key)
	defer func() {
		if e := sub.Close(); e != nil {
			err = errors.Join(err, e)
		}
	}()
	if _, err := sub.Receive(ctx); err != nil {
		return fmt.Errorf("subscribe: %w", err)
	}
	ready()
	// the client connects and subscribes again by itself, and says so
	events := sub.ChannelWithSubscriptions()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case _, open := <-events:
			if !open {
				return errors.New("the subscription is closed")
			}
			changed()
		}
	}
}
