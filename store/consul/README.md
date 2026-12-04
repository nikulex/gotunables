# store/consul: the KV store of Consul

```go
// go get github.com/nikulex/gotunables/store/consul
t, err := tunables.New(Config{}, tunables.WithStore(consul.New("http://127.0.0.1:8500", "shop/settings")))
defer t.Close()
```

- The whole settings struct is one key, written as YAML that can be read and edited in Consul (below);  the other instances follow at once, by blocking queries.
- A write happens only if nobody else wrote meanwhile (check-and-set).
- Consul limits a value to 512 KB.
- `consul.WithToken` is the ACL token, `consul.WithClient` the HTTP client.
- `consul.WithCodec(json.Marshal, json.Unmarshal)` writes JSON instead.

```yaml
title: Shop
max_items: 10
wait: 500ms
admins:
  - 101
  - 205
```

The keys are those of the settings (the `json` tags). A value saved as JSON by `v0.1.0` is read too, and written as YAML
at the next change; instances of `v0.1.0` cannot read YAML, so update all of them at once.

To try it with Consul in Docker: [demo/consul](../../demo/consul/README.md).

Tests against a real server: `TUNABLES_CONSUL=http://127.0.0.1:8500 go test ./...`
