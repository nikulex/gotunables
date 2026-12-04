# store/consul: the KV store of Consul

```go
// go get github.com/nikulex/gotunables/store/consul
t, err := tunables.New(Config{}, tunables.WithStore(consul.New("http://127.0.0.1:8500", "shop/settings")))
defer t.Close()
```

- The whole settings struct is one key; the other instances follow at once, by blocking queries.
- A write happens only if nobody else wrote meanwhile (check-and-set).
- Consul limits a value to 512 KB.
- `consul.WithToken` is the ACL token, `consul.WithClient` the HTTP client.
- `consul.WithCodec(yaml.Marshal, yaml.Unmarshal)` writes YAML instead of JSON.

To try it with Consul in Docker: [demo/consul](../../demo/consul/README.md).

Tests against a real server: `TUNABLES_CONSUL=http://127.0.0.1:8500 go test ./...`
