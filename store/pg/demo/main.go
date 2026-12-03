// Demo of several instances on one Postgres: `go run ./demo -dsn postgres://…` in store/pg. It keeps its settings
// in the row "tunables-demo" of tunables.settings.
package main

import (
	"database/sql"
	"flag"
	"log"
	"os"

	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" driver
	tunables "github.com/nikulex/gotunables"
	"github.com/nikulex/gotunables/demo/multiinstance/bootstrap"
	"github.com/nikulex/gotunables/store/pg"
)

func main() {
	dsn := flag.String("dsn", os.Getenv("TUNABLES_PG_DSN"), "the database (or TUNABLES_PG_DSN)")
	var db *sql.DB
	bootstrap.Run(func() bootstrap.Case {
		return bootstrap.Case{Port: 6800, Store: func(bootstrap.Setup) (tunables.Store, error) {
			if db == nil {
				if *dsn == "" {
					log.Fatal("give -dsn or set TUNABLES_PG_DSN")
				}
				var err error
				if db, err = sql.Open("pgx", *dsn); err != nil {
					return nil, err
				}
			}
			return pg.New(db, "tunables-demo"), nil
		}}
	})
}
