# webui: the settings page

The page that `t.Handler()` and `hub` serve. It is not written here: it is
[`embed/index.html`](https://github.com/nikulex/tuneboard/tree/main/embed) of tuneboard, which knows nothing of this
library and talks the protocol of its `PROTOCOL.md`. Go can embed only a file of its own module, so a copy is kept
here, generated from a tag of tuneboard. **Do not edit `index.html` and `version.go`**: the tests compare them.

## Using the library

Nothing to do: `go get github.com/nikulex/gotunables` brings the module with it.

## Taking a new page

1. In tuneboard: commit the change of `embed/index.html`, tag `vX.Y.Z`, push both.
2. Here, in `webui`: set the tag in the `//go:generate` line of `webui.go`, then

   ```
   go generate
   go test
   ```
3. Commit, tag `webui/vA.B.C`, push both.
4. In the root: require it (`GOWORK=off go get github.com/nikulex/gotunables/webui@vA.B.C`), test, commit, release.

Push a tag before anything asks for it: the Go proxy remembers for a long while that a version was not there. Never
move a pushed tag.

## Trying a change of the page before releasing it

With tuneboard beside this repository, in `webui`:

```
go run fetch.go ../../tuneboard/embed/index.html
```

and build the app with a `go.work` that has `./webui`. The tests fail until a tag is taken again.
