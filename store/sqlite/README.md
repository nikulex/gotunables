# store/sqlite

```go
// go get github.com/nikulex/gotunables/store/sqlite
db, err := sql.Open("sqlite", "app.db?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)") // modernc.org/sqlite
t, err := tunables.New(Config{}, tunables.WithStore(sqlite.New(db, "shop")))
defer t.Close()
```

- Any driver of `database/sql` will do. Set a busy timeout.
- The settings are one row of `tunables_settings`, made on first use.
- For processes that share the file on one machine. SQLite tells nobody about changes: they look every second
  (`sqlite.WithPoll`).
- `sqlite.WithCodec(yaml.Marshal, yaml.Unmarshal)` writes YAML instead of JSON.

Tests: `go test ./...`
