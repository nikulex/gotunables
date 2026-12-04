// Package etcd keeps gotunables settings in a key of etcd and syncs running instances instantly with a watch.
//
//	client, _ := clientv3.New(clientv3.Config{Endpoints: []string{"127.0.0.1:2379"}}) // go.etcd.io/etcd/client/v3
//	t, err := tunables.New(Config{}, tunables.WithStore(etcd.New(client, "/shop/settings")))
//	defer t.Close()
package etcd

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/nikulex/gotunables/internal/kv"
	clientv3 "go.etcd.io/etcd/client/v3"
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
func New(client *clientv3.Client, key string, opts ...Option) *Store {
	config := kv.Defaults()
	for _, opt := range opts {
		opt(&config)
	}
	return &Store{kv.New("etcd "+key, backend{client, key}, config)}
}

type backend struct {
	client *clientv3.Client
	key    string
}

func (b backend) Get(ctx context.Context) ([]byte, string, error) {
	res, err := b.client.Get(ctx, b.key)
	if err != nil {
		return nil, "", err
	}
	if len(res.Kvs) == 0 {
		return nil, "", nil
	}
	return res.Kvs[0].Value, strconv.FormatInt(res.Kvs[0].ModRevision, 10), nil
}

func (b backend) Put(ctx context.Context, data []byte, version string) error {
	var revision int64 // of a key that is not there
	if version != "" {
		var err error
		if revision, err = strconv.ParseInt(version, 10, 64); err != nil {
			return err
		}
	}
	res, err := b.client.Txn(ctx).
		If(clientv3.Compare(clientv3.ModRevision(b.key), "=", revision)).
		Then(clientv3.OpPut(b.key, string(data))).
		Commit()
	if err != nil {
		return err
	}
	if !res.Succeeded {
		return kv.ErrChanged
	}
	return nil
}

func (b backend) Listen(ctx context.Context, ready, changed func()) error {
	ctx, cancel := context.WithCancel(clientv3.WithRequireLeader(ctx))
	defer cancel()
	start, stop := context.WithTimeout(ctx, kv.Timeout)
	defer stop()
	now, err := b.client.Get(start, b.key)
	if err != nil {
		return fmt.Errorf("start watching: %w", err)
	}
	events := b.client.Watch(ctx, b.key, clientv3.WithRev(now.Header.Revision+1))
	ready()
	for res := range events {
		if err := res.Err(); err != nil {
			return err
		}
		changed()
	}
	return errors.New("the watch is closed")
}
