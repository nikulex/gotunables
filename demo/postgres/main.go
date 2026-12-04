// One instance of an app that keeps its settings in Postgres. Every instance is started by hand: see README.md. The
// settings are in the row "tunables-demo" of tunables.settings.
package main

import (
	"database/sql"
	"flag"
	"log"
	"net/http"
	"os"

	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" driver
	tunables "github.com/nikulex/gotunables"
	"github.com/nikulex/gotunables/store/pg"
	"github.com/nikulex/gotunables/webui"
)

type Config struct {
	Title    string `json:"title" tune:"default:Shop"`
	MaxItems int    `json:"max_items" tune:"name:Max items; default:10; min:1; max:100; ui:slider"`
	Open     bool   `json:"open" tune:"default:true"`
}

func main() {
	dsn := flag.String("dsn", os.Getenv("TUNABLES_PG_DSN"), "the database (or TUNABLES_PG_DSN)")
	address := flag.String("addr", "127.0.0.1:6801", "address of this instance")
	flag.Parse()
	if *dsn == "" {
		log.Fatal("give -dsn or set TUNABLES_PG_DSN")
	}
	db, err := sql.Open("pgx", *dsn)
	if err != nil {
		log.Fatal(err)
	}
	t, err := tunables.New(Config{},
		tunables.WithName("Instance "+*address),
		tunables.WithPage(webui.HTML),
		tunables.WithStore(pg.New(db, "tunables-demo")),
	)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("instance: http://%s/", *address)
	log.Fatal(http.ListenAndServe(*address, t.Handler()))
}
