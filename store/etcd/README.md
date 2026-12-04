# store/etcd

```go
// go get github.com/nikulex/gotunables/store/etcd
client, err := clientv3.New(clientv3.Config{Endpoints: []string{"127.0.0.1:2379"}}) // go.etcd.io/etcd/client/v3
t, err := tunables.New(Config{}, tunables.WithStore(etcd.New(client, "/shop/settings")))
defer t.Close()
```

- The settings are one key; the other instances follow at once, by a watch.
- A write happens only if nobody else wrote meanwhile (a transaction on the revision).
- `etcd.WithCodec(yaml.Marshal, yaml.Unmarshal)` writes YAML instead of JSON.

Tests against a real server: `TUNABLES_ETCD=127.0.0.1:2379 go test ./...`
