// One instance of an app with no database between the instances (the peers package), keeping the settings in a file
// of its own. Every instance is started by hand: see README.md. The same on Postgres: demo/postgres.
package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	tunables "github.com/nikulex/gotunables"
	"github.com/nikulex/gotunables/hub"
	"github.com/nikulex/gotunables/peers"
	"github.com/nikulex/gotunables/webui"
)

type Config struct {
	Title    string `json:"title" tune:"default:Shop"`
	MaxItems int    `json:"max_items" tune:"name:Max items; default:10; min:1; max:100; ui:slider"`
	Open     bool   `json:"open" tune:"default:true"`
}

func main() {
	address := flag.String("addr", "127.0.0.1:6781", "address of this instance")
	list := flag.String("peers", "http://127.0.0.1:6781,http://127.0.0.1:6782,http://127.0.0.1:6783", "the addresses of all instances")
	useHub := flag.Bool("hub", false, "start the hub instead of an instance: one page for all of them, on 127.0.0.1:6780")
	flag.Parse()
	// here the instances are known beforehand; peers.DNS and the other discoveries find them as they come and go
	instances := peers.Static(strings.Split(*list, ",")...)

	if *useHub {
		h, err := hub.New([]hub.App{{Name: "demo", Instances: instances}}, hub.WithPage(webui.HTML))
		if err != nil {
			log.Fatal(err)
		}
		log.Print("hub: http://127.0.0.1:6780/demo/")
		log.Fatal(http.ListenAndServe("127.0.0.1:6780", h))
	}

	file := filepath.Join(os.TempDir(), "gotunables-"+strings.ReplaceAll(*address, ":", "-")+".json")
	t, err := tunables.New(Config{},
		tunables.WithName("Instance "+*address),
		tunables.WithPage(webui.HTML),
		tunables.WithStore(peers.New(instances, peers.WithFile(file))),
	)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("instance: http://%s/  kept in %s", *address, file)
	log.Fatal(http.ListenAndServe(*address, t.Handler()))
}
