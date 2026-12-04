// An app that does not host the settings page: it serves only their API (t.API()), the page is in tuneboard. How to run
// it and to deploy tuneboard is in README.md.
package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"path/filepath"

	tunables "github.com/nikulex/gotunables"
)

type Config struct {
	Title    string `json:"title" tune:"default:Shop"`
	MaxItems int    `json:"max_items" tune:"name:Max items; default:10; min:1; max:100; ui:slider"`
	Open     bool   `json:"open" tune:"default:true"`
}

func main() {
	address := flag.String("addr", "127.0.0.1:6859", "address to serve on")
	file := flag.String("file", filepath.Join(os.TempDir(), "gotunables-tuneboardsource.json"), "the file the settings are kept in")
	flag.Parse()
	token := os.Getenv("TUNEBOARD_TOKEN")
	if token == "" {
		log.Fatal("set TUNEBOARD_TOKEN, the same that tuneboard is given")
	}
	t, err := tunables.New(Config{},
		tunables.WithName("Shop"),
		tunables.WithDescription("An app without a settings page of its own"),
		tunables.WithFile(*file),
		tunables.WithToken(token),
	)
	if err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/tunables/", http.StripPrefix("/tunables", t.API()))
	log.Printf("settings API: http://%s/tunables  kept in %s", *address, *file)
	log.Fatal(http.ListenAndServe(*address, mux))
}
