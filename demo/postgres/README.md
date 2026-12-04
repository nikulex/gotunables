# Several instances on one Postgres

A Postgres to try with:

```
docker run --rm -p 127.0.0.1:55432:5432 -e POSTGRES_HOST_AUTH_METHOD=trust postgres:17
```

Then start every instance by hand, each in a terminal of its own, in `demo`:

```
export TUNABLES_PG_DSN='postgres://postgres@127.0.0.1:55432/postgres?sslmode=disable'
go run ./postgres -addr 127.0.0.1:6801
go run ./postgres -addr 127.0.0.1:6802
```

Open http://127.0.0.1:6801/, change a setting and reload http://127.0.0.1:6802/. The settings are in the row
`tunables-demo` of `tunables.settings`.
