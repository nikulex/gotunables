package sqlite

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/nikulex/gotunables/internal/kv/kvtest"
	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

func TestStore(t *testing.T) {
	kvtest.Run(t, func(t *testing.T) kvtest.Open {
		file := filepath.Join(t.TempDir(), "settings.db")
		return func() kvtest.Store { // a pool of its own, as another process has
			db, err := sql.Open("sqlite", file+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := db.Close(); err != nil {
					t.Error(err)
				}
			})
			return New(db, "shop", WithPoll(50*time.Millisecond))
		}
	})
}
