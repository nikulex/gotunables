# gotunables

Declarative runtime config for Go. Describe settings as structs and expose them as a tuneboard-compatible source (name, description, schema, live values).

> Early version, the API may change.

```go
type Config struct {
	Checkout struct {
		Enabled  bool   `json:"enabled" tune:"name:New checkout; desc:Use the new flow"`
		MaxItems int    `json:"max_items" tune:"default:10; min:1; max:100"`
		Color    string `json:"color" tune:"default:blue; enum:blue,green,red"`
	} `json:"checkout" tune:"name:Checkout"`
	Retry struct {
		Backoff time.Duration `yaml:"backoff" tune:"default:500ms; min:10ms; max:1m"`
	} `yaml:"retry"`
}

t, err := tunables.New(Config{},
	tunables.WithName("shop"),
	tunables.WithPage(webui.HTML),              // the settings page: import "github.com/nikulex/gotunables/webui"
	tunables.WithFile("tunables.json"), // optional: keep changes between restarts
)
if err != nil { ... }

// the settings page + API; keep it off public listeners (VPN / loopback behind a proxy)
go http.ListenAndServe("127.0.0.1:9090", t.Handler())

if t.Get().Checkout.Enabled { ... } // a plain struct, a change shows up on the next Get()
```

## Try it

| example | run | open |
|---|---|---|
| one instance, the page in it, a JSON file | `cd demo && go run ./embedded` | http://127.0.0.1:6767/ |
| several instances, the page in each, a file each (`peers`) | `cd demo && go run ./multiinstance -addr 127.0.0.1:6781`, [and more](demo/multiinstance/README.md) | http://127.0.0.1:6781/ |
| several instances, the page in each, one Postgres (`store/pg`) | `cd demo && go run ./postgres -dsn 'postgres://…'`, [more](demo/postgres/README.md) | http://127.0.0.1:6801/ |
| one page for several instances (`hub`) | `cd demo && go run ./multiinstance -hub`, with instances running | http://127.0.0.1:6780/demo/ |
| settings and service discovery in Consul (`store/consul`) | [in Docker](demo/consul/README.md) | http://127.0.0.1:6821/ |
| [tuneboard](https://github.com/nikulex/tuneboard): one page for several apps, users, log | [an app for it](demo/tuneboardsource/README.md) | http://127.0.0.1:6767/ |

An app that leaves the page to tuneboard, and how to deploy tuneboard, is in
[demo/tuneboardsource](demo/tuneboardsource/README.md). Every example has a README on how to run it.

## Which to take

| | |
|---|---|
| one app, one instance | the page in it: `tunables.WithPage(webui.HTML)` and `t.Handler()` |
| several instances, there is a database or a key-value storage | its `store/…` module, the same page |
| several instances, no database | `peers` |
| one page for them, set by configuration | `t.API()` in the apps, `hub` or `cmd/tunables-hub` |
| several apps, people who sign in, who changed what | `t.API()` in the apps, [tuneboard](https://github.com/nikulex/tuneboard) |

The library opens no port itself: you give `t.Handler()` to your own server, on any address.

## Schema

- Field types: `bool`, `string`, every size of int and uint (`int8` ... `uint64`), `float32`, `float64`, `time.Duration`.
  A slice `[]T` or a `tunables.Set[T]` of any of those is a list or a set. Nested and embedded structs are groups.
  A pointer `*T` is a setting only with `source:` (see below). Anything else (maps, other pointers, `[]byte`, lists of
  lists) is an error, unless the field is tagged `tune:"-"`.
- Key = path of names joined by dots (`checkout.max_items`). A field's name comes from its `json` tag, then
  `yaml`, then the lower-cased Go name (`json:"-"` skips it).
- Everything else is one tag, `tune`, with `key:value` options separated by `;`:

  | option | |
  |---|---|
  | `name` | display name in the UI (on a nested struct: the group title). Default: the key segment with a capital letter, `max_items` becomes "Max items" |
  | `desc` | description (also on a nested struct) |
  | `default` | the default (otherwise the value in the struct you pass to `New`) |
  | `enum` | allowed values of a string field: `enum:blue,green,red` |
  | `min`, `max` | bounds of a number; durations like `min:10ms`. For a list or a set: of each item |
  | `minlen`, `maxlen` | how many items a list or a set may hold (at most 1000 anyway) |
  | `source` | the data source the ids are picked from (see "Picking from existing data") |
  | `custom` | with `source`: `custom:true` lets an id the source does not know be added by hand too |
  | `collapsed` | on a nested struct only: `collapsed:true` shows the group folded until someone opens it (the page remembers what they chose, by source). A folded group still tells that something in it is not saved, and a folded Rule says what it holds: "only rs, ua | except safari" |
  | `flatten` | on a nested struct only: `flatten:true` makes its fields the ones of the struct around it, one level less (a Feature does it for its targeting) |
  | `key` | the key segment instead of the json/yaml name |
  | `precision` | digits shown after the point of a float (0 to 10): `precision:2` draws `0.20` and `1.00`, so the number never changes width. Default: as many as the step has |
  | `ui` | the component that edits the field; the first one is the default: bool `switch` or `checkbox`, enum `select` or `buttons`, number `counter`, `slider` (needs `min` and `max`) or `input`, string `input` or `textarea`, duration `input` |

  `tune:"-"` skips a field. A typo in an option name is an error at `New`.
- **Lists and sets.** `[]string` keeps the order and the repeats; `tunables.Set[int64]` has neither (`Has`, `Len`,
  `Items`, `NewSet`), and is stored as a sorted JSON array. In the UI both are chips with an input of the item's
  own type; `enum`, `min`, `max` and `precision` apply to each item, and a `default` is `1,2,3` or a JSON array
  (`["a,b","c"]` when an item has a comma). A saved list with one invalid item falls back to the default as a
  whole. `Set("admins", []int64{1, 2})` takes a slice or a Set.

  ```go
  Admins  tunables.Set[int64] `json:"admins" tune:"desc:Telegram ids; min:1"`
  Origins []string            `json:"origins" tune:"maxlen:5; default:https://a.example"`
  Waits   []time.Duration     `json:"waits" tune:"default:1s,5s; min:100ms; max:10m"`
  ```
- **Picking from existing data.** A setting that holds ids of things that live elsewhere (users, communities,
  products) is not typed in: it is searched for by name, with a picture. Register a `DataSource` and refer to it:

  ```go
  t, err := tunables.New(Config{}, tunables.WithSource("users", tunables.DataSource[uint]{
      // what is typed: at most limit entries after the first offset ones (the list is read page by page as it is scrolled,
      // in the same order every time); an empty query is the list that opens first
      Search: func(ctx context.Context, query string, limit, offset int) ([]tunables.Item[uint], error) { ... },
      // or, for a source that takes a token (a cursor) and not an offset, set SearchToken instead of Search:
      //   SearchToken: func(ctx context.Context, query string, limit int, token string) (tunables.Page[uint], error) { ... },
      // the first page is asked for with an empty token, and the page says the token of the next one (Page.Next, empty at the end)
      // the entries of these ids (the ones that do not exist are left out): shows the chosen, checks a change
      Get: func(ctx context.Context, ids []uint) ([]tunables.Item[uint], error) { ... },
  }))

  type Config struct {
      Admins tunables.Set[uint] `json:"admins" tune:"source:users; maxlen:5"` // any number
      Owner  *uint              `json:"owner" tune:"source:users"`            // one, or nobody (nil)
      Chain  []uint             `json:"chain" tune:"source:users"`            // in this order
  }
  ```

  `tunables.Item[ID]` is `{ID, Name, ImageSrc}`; the picture is small (drawn 24px), an `https` URL or a `data:image/`
  URI. The id type (int, uint, string, of any size) must be the type of the setting or of its item: `New` checks it,
  and that every `source:` is registered. In the UI a list or a set shows the chosen ones as chips with their pictures
  under an input, and the list opens under it; one value is a select that shows what is chosen, with the search in its
  list and a cross to choose nobody (for a `*T`). The search waits 250 ms after typing, the earlier request is cancelled. A change is refused when one of its
  ids is not found by `Get`; an id that was saved and deleted later stays, and is shown as "not found". `Search` and
  `Get` are cut off after 5 seconds, `limit` is at most 50, a query at most 100 characters, and what they fail with
  goes to the log, not to the page. With `custom:true` the page also offers **Add "…" as typed** on top of the list
  whenever what was typed is an id (also when something was found; Ctrl/Cmd+Enter does it from the keyboard, Enter when
  nothing was found), and such an id is not checked against `Get`: for a chat the source does not list yet. `min`, `max`,
  `enum` and `precision` do not go with `source`. `tunables.StaticSource(items)` makes a source of a fixed list, and
  `tunables.CombineSources(a, b)` one of several (what a program adds to a list that a package has). A `Set(key, nil)`
  or `Reset` makes a `*T` nobody. The demo picks users of a public test API (`cd demo && go run ./embedded`, page People).
- `Get()` returns an immutable snapshot. `Set(key, value)` / `Reset(key)` do what the UI does.

## Features and targeting

A `tunables.Feature[T]` is a setting with a switch (`enabled`) and **groups** of targeting: each group is a name and a `T`, a
struct of `tunables.Rule`s that say for whom it is on. A request is in the targeting when it is in **any** group, and in a group
when every one of its Rules lets it in; a feature with no group is for everybody. A `Rule[V]` is two sets, `Include` ("only
these", empty: everybody) and `Exclude` ("all but these", wins over `Include`); the options of its tag (`enum`, `source`,
`custom`, `minlen`...) are the options of both. You declare the targeting yourself, as a struct of Rules, and the info it is checked against, as a struct with a field of
the same name for each Rule:

```go
type Targeting struct {
    Country  tunables.Rule[string] `json:"country" tune:"name:Country; desc:Where from"`
    Provider tunables.Rule[string] `json:"provider" tune:"enum:google,telegram,email"`
    UserID   tunables.Rule[uint]   `json:"users" tune:"name:People; source:users"`
}
type Info struct {
    Country  string
    Provider string
    UserID   uint `target:"key"` // who the request is for: a share of the traffic is cut by it (it is a Rule's field as well)
}
type Config struct {
    Features struct {
        NewCheckout tunables.Feature[Targeting] `json:"new_checkout" tune:"name:New checkout"`
    } `json:"features"`
}

info := Info{Country: "rs", Provider: "google", UserID: 7}
if t.Get().Features.NewCheckout.IsEnabled(&info) { ... } // enabled, and the info is in the targeting
```

That is all a program writes. For a hot path there is a `Matcher` (below): the same answer with no reflection.

- **The page.** A feature is its switch (`enabled`, in its heading, by the button that folds it) and its groups: each a card with
  a name that is changed in its heading, its rules, and a cross that takes it away; **Add group** is under them. A group shows
  the rules that hold something: the others are added from a dialog (**Add targeting**, under the rules of the group; the names
  and descriptions of the rules, with a search, and a rule that is added comes last). A rule is one list with a switch **Only** | **Except**
  in the row of its search (the switch moves what was chosen to the other side; a rule that holds both, set through the API, shows both
  lists). A feature that is off has its groups folded away, at once when the switch is turned, before it is saved.
  What is added, taken away or changed is kept on the page until **Save**, which sends the groups of a feature as one value.
- **The API.** The groups of a feature are one value, `features.new_checkout.groups`, a list of `{id, name, percent, random, targeting}` (the same JSON as
  the store holds): `PUT /values/features.new_checkout.groups` replaces the list and checks every group, the ids (letters, digits, `-`, `_`;
  made when empty), the values against `enum` and the sources; at most 50 groups. `Set(key, []tunables.Group[T]{...})` does the same from
  Go, and `Reset` goes back to the groups the program gave in the struct it passed to `New`. A change is one step: a group never
  exists without its rules for a moment.
- **A share of the traffic.** A group can be for a part of what its Rules let in: `percent` (0 to 100; all of it when there is none; the
  page has a button for it by the name of the group: a slider, and how the part is cut, *murmurhash* or *random*). The part is cut by the MurmurHash3 of the *key* of the info, a field tagged `target:"key"` (a
  user id, a session, a device: a text or a whole number), together with the feature and the group: the same user is always on the
  same side, a share that grows only takes people in, and two groups of 10% are not the same 10%. A key may have a Rule of its own
  too, as any field. With no key (the info has none, or it is empty), or with `random` on the group, each check is the luck of
  the draw. A group that holds out the request lets the next group try, so groups can be a share of one kind of request each.
- **Metrics.** `tunables.WithObserver(func(tunables.Check))` is told of every call of `IsEnabled` (of a `Feature` or a `Matcher`): the key of the
  feature, the name of the group that let the request in (its id when it has no name; empty for none), and the answer. The
  `metrics/prom` module counts them for Prometheus: `tunables.New(cfg, prom.Observer(prometheus.DefaultRegisterer))` gives
  `tunables_feature_checks_total{feature, group, result}`. A program that has no observer pays nothing.
- **The info.** Each Rule reads the field of the info with its name: a value of the Rule's type, or a slice of them (the
  languages of a browser: one has to be in, none may be out). A field that holds nothing (an empty text, 0) is *unknown*:
  a Rule that names who is in does not match it, one that only names who is out does. Embedded structs work as in Go,
  which is how an info is extended.
- **The check, both ways.** `tunables.CheckInfo[Targeting, Info]()`, once, in a test or at the start (a `Matcher` does it when it is made) fails for a Rule
  that the info has no field for, a field of another type, and for a field of the info that no Rule is for: a field that
  is not meant for targeting says so with the tag `target:"-"`. A Rule that finds nothing silently does nothing, and this
  is what tells.
- **Speed.** What reflection is needed (where each Rule and its field are, by offset) is worked out once. A
  `Matcher[T, I]` then checks with no reflection and no allocation, as plain Go code of the types of the Rules (the
  info goes by a pointer). `feature.IsEnabled(info any)` does not need a Matcher: it finds the plan of the two types by itself,
  once (the reflection is cached), and costs a lookup, and a copy of the info unless it is a pointer. A Matcher cannot
  follow an embedded *pointer* (embed the struct itself); `IsEnabled` reads those by reflection.

### HTTP targeting: `httptargeting`

The targeting of a web request (the place of the address, the languages, the browser, the system, the kind of device) is
a module of its own, `github.com/nikulex/gotunables/httptargeting`, so that this one has no dependencies: see its README (the geo
database file and the ISO lists are two more modules beside it, `httptargeting/geo/mmdb` and `httptargeting/geo/iso`). Its
`Info` and `Targeting` work with `Feature` and `Matcher` as any you declare yourself, and are embedded into your own to extend them.

## A page hosted for the apps

[tuneboard](https://github.com/nikulex/tuneboard) is given only addresses and one token for all of them,
`TUNEBOARD_TOKEN`: give every app the same, `tunables.WithToken(os.Getenv("TUNEBOARD_TOKEN"))`.

The page is that of [tuneboard](https://github.com/nikulex/tuneboard), kept in the module [`webui`](webui/README.md).
The app imports it and gives it with `tunables.WithPage(webui.HTML)` (a hub: `hub.WithPage`); an app that only has
`t.API()` carries no page. It talks to the API with relative addresses, so another server can serve it for an app that has only
`t.API()`, as `hub` and tuneboard do; what it asks and what a server may fill in is in `PROTOCOL.md` of tuneboard.

## Public settings (for a front end)

A setting is private unless its tag says `public` (`tune:"public"`, or `public:true`): on a field, or on a struct, for everything in it
(`public:false` on a field in it takes it out again). `t.PublicHandler(info)` is a read-only `http.Handler` that gives those, as JSON
in the shape of the settings; a public `Feature` is given as whether it is on *for this request* (`info` makes what it is asked
about from the request): never its groups or rules.

```go
Banner   string `json:"banner" tune:"public"`
Features struct {
    NewCheckout tunables.Feature[Targeting] `json:"new_checkout" tune:"public"`
} `json:"features"`

mux.Handle("GET /api/public", t.PublicHandler(func(r *http.Request) any { return NewInfo(r) }))
// {"banner": "…", "features": {"new_checkout": true}}
```

The handler has no authorization: mount it where the front end can reach it. Its answers are `Cache-Control: no-store`, since a feature
is on for some requests and off for others.

## Storage

Without a store, changes live in memory. A store keeps **the struct itself**:

```go
type Store interface {
	Load(dst any) error // dst is a *T already holding the defaults: decode onto it
	Save(src any) error // src is a *T
}
```

- `tunables.WithFile("tunables.json")`: JSON, written atomically (durations are nanoseconds there; use
  `tunables.FileWith(path, yaml.Marshal, yaml.Unmarshal)` for `500ms`).
- Fields missing from the saved data keep their defaults, so new fields are safe to add. A saved value that
  no longer passes `enum`/`min`/`max` falls back to the default (with a warning).
- **`store/`**: more stores, each a **separate module** (its driver is its own dependency; the main module has none).
  Add the one you use:

  | store | several instances | |
  |---|---|---|
  | `tunables.WithFile` (main module) | no | one JSON file, written atomically; for one instance |
  | [`store/pg`](store/pg) | yes, `LISTEN/NOTIFY` | Postgres, own schema `tunables` |
  | [`store/redis`](store/redis) | yes, pub/sub | Redis or Valkey |
  | [`store/etcd`](store/etcd) | yes, watch | etcd |
  | [`store/consul`](store/consul) | yes, blocking queries | the KV store of Consul |
  | [`store/kubernetes`](store/kubernetes) | yes, watch | a ConfigMap |
  | [`store/sqlite`](store/sqlite) | on one machine, looked for every 1s | SQLite |
  | [`store/s3`](store/s3) | yes, looked for every 5s | an object in S3, needs conditional writes |
  | [`peers`](peers) (main module) | yes, over their APIs | no database: each instance holds the settings and sends the changes to the others |

  A store is `Load`/`Save` on the struct. For several instances it implements more: `Watcher`
  (`Watch(onChange) (stop, err)`) makes them follow each other at once (if `Watch` cannot start, `New` fails
  rather than running unsynced), and `Updater` (`Update(dst, change)`: load, change and save in one step) keeps
  changes made at the same time from undoing each other. A store of your own for a shared place needs both.

  ```go
  // go get github.com/nikulex/gotunables/store/pg
  db, _ := sql.Open("pgx", dsn) // pgx stdlib driver
  t, err := tunables.New(Config{}, tunables.WithStore(pg.New(db, "shop")))
  defer t.Close()
  ```

  `store/pg` keeps one JSONB row per app (`tunables.settings`), creates the schema on first use (the role needs
  `CREATE`, or run `pg.Schema` yourself), changes it in a transaction under a lock, sends `NOTIFY` in that transaction and reconnects
  its listener on its own. Instances of one app must share the name given to `pg.New`.

### Without a database: `peers`

```go
store := peers.New(peers.DNS("http://shop-headless:9090/"), // who else runs
    peers.WithToken(token),             // the same as tunables.WithToken
    peers.WithFile("tunables.json"))    // optional: survives a restart of all instances
t, err := tunables.New(Config{}, tunables.WithStore(store), tunables.WithToken(token))
defer t.Close()
go http.ListenAndServe(":9090", t.Handler()) // the others reach this one here: a private network
```

A `Discovery` returns the base URLs of the handlers of the instances: `peers.DNS` (a name that resolves to each of
them), `peers.Static`, `consul.Discovery` (`peers/consul`: the healthy instances of a service),
`kubernetes.Discovery` (`peers/kubernetes`: the ready endpoints of a Service, by its EndpointSlices) or a
`peers.DiscoveryFunc` that asks etcd or anything else. A change is sent to all of
them at once (`POST /sync`, part of `t.Handler()`, behind the same token); each setting carries the time it was set and
the later one stays; everything is also exchanged every 10s (`WithInterval`) and at the start, so an instance that was
away catches up. The API answers before the others have the change, and the groups of a feature are one setting. With a
database that every instance uses, prefer a store on it.

`internal/cluster` runs several instances with their APIs and checks that every one of them follows; both `peers` and
`store/pg` (with `TUNABLES_PG_DSN`) pass the same scenarios.

## One page for many instances: `hub`

Mounting `t.Handler()` in every instance costs nothing until it is asked: it opens no port, and the page is one file
in the binary. When there are many instances or apps, the page can live on a server of its own instead:

```go
// in the app: the API only, on a private network
mux.Handle("/tunables/", http.StripPrefix("/tunables", t.API()))

// on the other server
h, err := hub.New([]hub.App{{Name: "shop", Instances: peers.DNS("http://shop-headless:9090/tunables"), Token: appToken}},
    hub.WithToken(peopleToken))
http.ListenAndServe("127.0.0.1:6767", h) // the page of the app is at /shop/
```

or with no code, `go run github.com/nikulex/gotunables/cmd/tunables-hub -config hub.json` (see
[the command](cmd/tunables-hub/main.go)). The hub holds no settings and needs nothing of the types of the apps: the
apps keep the values, check the changes and answer the data sources; the hub finds an instance, keeps to it while it
answers, and passes the requests of the page on. The instances still need a store that keeps them in step (`store/pg`
or `peers`).

## HTTP API (protocol 1)

| | |
|---|---|
| `GET /` | the UI: one embedded HTML file, no build, works on phones. Click a group's heading to open it on its own page (`#/checkout.button`) with the breadcrumbs in the navbar (every parent is a link). Edits are collected (the changed fields get an orange *); a sticky header shows **Save** (Ctrl/Cmd+S) and **Discard** while there are any |
| `GET /meta` | `{"name", "description", "protocol": 1}` |
| `GET /schema` | `{"groups": [{key, name, desc, rule, feature, collapsed}], "fields": [{key, name, type, ui, desc, default, value, modified, enum, min, max, precision}]}`; a field with `source` has `ui: "picker"` and the name of the source, one that may be nobody has `optional: true` and a `null` value; a list or a set has `type: "list"\|"set"` and `item` (the type of an item; `enum`, `min`, `max`, `precision` are the item's), `minlen`, `maxlen`, and its `value` is an array | |
| `PUT /values/{key}` | body `{"value": ...}` (`null` for a `*T` with nobody), returns the updated field |
| `GET /sources/{name}/search?q=&limit=&offset=` | the entries of a data source that match: `{"items": [{id, name, image}], "more": bool}`; `limit` 1 to 50, default 20; the page reads further ones as the list is scrolled. A source that is read by a token answers also with `"next"` (the token to send back as `after=` instead of `offset=`, at most 1000 characters) |
| `GET /sources/{name}/items?id=&id=` | the entries of these ids (up to 100), the ones that exist: `{"items": [...]}` |
| `DELETE /values/{key}` | back to the default |
| `POST /sync` | only with a store that is a `Syncer` (`peers`): what the instances send each other |

Types on the wire: `bool`, `string`, `enum`, `int`, `float`, `duration` (a string like `"500ms"`).
`modified` means "differs from the default".

## Safety

- Anyone who reaches the handler can change your settings. Serve it on a loopback / VPN listener.
- `WithToken` adds a bearer token. Writes also need `Content-Type: application/json` and a same-host `Origin`
  (the reverse proxy must pass the original `Host`).
- The page may show pictures from `https:` and `data:` only (`img-src`), and every picture is asked for by the browser of
  whoever opens the page, with no `Referer`: the picture hosts see their address. Serve pictures from your own host if that matters.
- The sources are read-only and behind the same token as everything else.
- Mount under a prefix with a trailing slash: `mux.Handle("/tunables/", http.StripPrefix("/tunables", t.Handler()))`.

## License

[MIT](LICENSE). The settings page in [`webui`](webui) is that of tuneboard and has its [own license](webui/LICENSE):
free to use in your apps, not to be sold as a competing service.
