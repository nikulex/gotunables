// Demo of several instances with no database between them (the peers package), each keeping the settings in a file
// of its own:
//
//	go run ./demo/multiinstance        # a page on every instance
//	go run ./demo/multiinstance -hub   # the instances serve only their API, one page on a hub
//
// Change a setting on any of them and see every instance print it, and every file get it. The same on Postgres:
// store/pg/demo.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	tunables "github.com/nikulex/gotunables"
	"github.com/nikulex/gotunables/demo/multiinstance/bootstrap"
	"github.com/nikulex/gotunables/peers"
)

func main() {
	hub := flag.Bool("hub", false, "the page on a hub alone")
	dir := flag.String("dir", filepath.Join(os.TempDir(), "gotunables-multiinstance"), "where the files of the instances are")
	bootstrap.Run(func() bootstrap.Case { // after the flags are read
		return bootstrap.Case{Port: 6780, Hub: *hub, Store: func(s bootstrap.Setup) (tunables.Store, error) {
			if err := os.MkdirAll(*dir, 0o700); err != nil {
				return nil, err
			}
			file := filepath.Join(*dir, "instance-"+s.Name+".json")
			fmt.Printf("instance %s keeps its settings in %s\n", s.Name, file)
			return peers.New(s.Instances, peers.WithFile(file), peers.WithToken(s.Token), peers.WithLogger(s.Logger)), nil
		}}
	})
}
