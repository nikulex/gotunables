# Several instances without a database

Instances of an app sync with each other (`peers`), each keeping the settings in a file of its own in the temporary
directory. Start every instance by hand, each in a terminal of its own, from the root of the repository:

```
go run ./demo/multiinstance -addr 127.0.0.1:6781
go run ./demo/multiinstance -addr 127.0.0.1:6782
go run ./demo/multiinstance -addr 127.0.0.1:6783
```

Open http://127.0.0.1:6781/, change a setting and reload http://127.0.0.1:6782/. Stop an instance, change something on
another and start it again: it catches up.

One page for all of them (`hub`), in one more terminal:

```
go run ./demo/multiinstance -hub
```

It is at http://127.0.0.1:6780/demo/.

The instances know of each other from `-peers` (default: the three above). Warnings about a refused connection mean
that one of them is not running.
