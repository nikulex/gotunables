# Settings and instances in Consul

Consul is both the store of the settings (its KV store) and the service discovery.

Start it, in `store/consul/demo`:

```
docker compose up -d
```

Then start every instance by hand, each in a terminal of its own, in `store/consul`:

```
go run ./demo -addr 127.0.0.1:6821
go run ./demo -addr 127.0.0.1:6822
```

- Open http://127.0.0.1:6821/, change a setting and reload http://127.0.0.1:6822/.
- Consul shows the instances and the key `shop/settings` at http://127.0.0.1:8500/.
- One page for the instances Consul knows: `go run ./demo -hub`, then http://127.0.0.1:6820/shop/.
- In [tuneboard](https://github.com/nikulex/tuneboard): start the instances with `TUNEBOARD_TOKEN` set to its token
  and add the source `consul://127.0.0.1:8500/shop`.

Ctrl+C takes an instance out of Consul. To end, in `store/consul/demo`:

```
docker compose down -v
```

`-v` removes the saved settings too.
