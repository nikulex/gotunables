# One app with the settings page in it

The settings are kept in a JSON file. Run from the root of the repository:

```
go run ./demo/embedded
```

Open http://127.0.0.1:6767/ and change a value: the terminal prints the new config.

| flag | default | |
|---|---|---|
| `-addr` | `127.0.0.1:6767` | the address to serve on |
| `-file` | `gotunables-demo.json` in the temporary directory | the file the settings are kept in |

`GET /try` says what is on for the one who asks: `/try?country=rs&lang=en,sr&provider=google&user=3`.

The people to choose from are read from https://dummyjson.com/users, so those fields need the internet.

6767 is also the port of [tuneboard](https://github.com/nikulex/tuneboard): to run both, give
`-addr 127.0.0.1:6768`.
