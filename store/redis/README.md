# store/redis: Redis or Valkey

```go
// go get github.com/nikulex/gotunables/store/redis
client := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:6379"}) // github.com/redis/go-redis/v9
t, err := tunables.New(Config{}, tunables.WithStore(redis.New(client, "shop:settings")))
defer t.Close()
```

- The settings are one string under the key; a change is published on the channel of the same name, so the other
  instances follow at once.
- A write happens only if nobody else wrote meanwhile (a Lua script), so changes made at the same time are all kept.
- **The server has to keep its data**: `appendonly yes` (by default only snapshots are taken, and what came after the
  last one is lost) and `maxmemory-policy noeviction`.
- `redis.WithCodec(yaml.Marshal, yaml.Unmarshal)` writes YAML instead of JSON.

Tests against a real server: `TUNABLES_REDIS=127.0.0.1:6379 go test ./...`
