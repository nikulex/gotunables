# Features targeted at web requests

The demo is a module of its own. In `httptargeting/demo`:

```
go run .
```

Open http://127.0.0.1:6767/#/features, turn a feature on, add a targeting and press **Save**. Then ask what is on for a
request:

```
curl -A 'Mozilla/5.0 (iPhone)' -H 'Accept-Language: sr' http://127.0.0.1:6767/try
```

The countries are the ISO lists. With a geo database file there are regions and cities too:

```
MMDB=file.mmdb go run .
```
