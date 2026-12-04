// Package sqlite keeps gotunables settings in a table of an SQLite database. SQLite tells nobody about changes, so
// the processes that share the file look at it every second (WithPoll). It works with any driver of database/sql.
//
//	db, _ := sql.Open("sqlite", "app.db?_pragma=busy_timeout(5000)") // modernc.org/sqlite
//	t, err := tunables.New(Config{}, tunables.WithStore(sqlite.New(db, "shop")))
//	defer t.Close()
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/nikulex/gotunables/internal/kv"
)

// Schema is the SQL that creates the table; it is also run on first use.
const Schema = `CREATE TABLE IF NOT EXISTS tunables_settings (
	name    TEXT    PRIMARY KEY,
	value   BLOB    NOT NULL,
	version INTEGER NOT NULL
)`

// Store implements tunables.Store, tunables.Watcher and tunables.Updater.
type Store struct{ *kv.Store }

type options struct {
	config kv.Config
	poll   time.Duration
}

// Option configures New.
type Option func(*options)

// WithCodec writes the settings in another form than JSON, e.g. yaml.Marshal and yaml.Unmarshal.
func WithCodec(marshal func(any) ([]byte, error), unmarshal func([]byte, any) error) Option {
	return func(o *options) { o.config.Marshal, o.config.Unmarshal = marshal, unmarshal }
}

// WithPoll is how often the changes of other processes are looked for (default: 1s).
func WithPoll(every time.Duration) Option { return func(o *options) { o.poll = every } }

// New returns a Store that keeps the settings of the app called name.
func New(db *sql.DB, name string, opts ...Option) *Store {
	o := options{config: kv.Defaults(), poll: time.Second}
	for _, opt := range opts {
		opt(&o)
	}
	return &Store{kv.New("sqlite "+name, &backend{db: db, name: name, poll: o.poll}, o.config)}
}

type backend struct {
	db   *sql.DB
	name string
	poll time.Duration

	mu    sync.Mutex
	ready bool
}

func (b *backend) ensure(ctx context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ready {
		return nil
	}
	if _, err := b.db.ExecContext(ctx, Schema); err != nil {
		return fmt.Errorf("create the table: %w", err)
	}
	b.ready = true
	return nil
}

func (b *backend) Get(ctx context.Context) ([]byte, string, error) {
	if err := b.ensure(ctx); err != nil {
		return nil, "", err
	}
	var data []byte
	var version int64
	err := b.db.QueryRowContext(ctx, `SELECT value, version FROM tunables_settings WHERE name = ?`, b.name).Scan(&data, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	return data, strconv.FormatInt(version, 10), nil
}

func (b *backend) Put(ctx context.Context, data []byte, version string) error {
	var res sql.Result
	var err error
	if version == "" {
		res, err = b.db.ExecContext(ctx, `INSERT INTO tunables_settings (name, value, version) VALUES (?, ?, 1)
			ON CONFLICT (name) DO NOTHING`, b.name, data)
	} else {
		res, err = b.db.ExecContext(ctx, `UPDATE tunables_settings SET value = ?, version = version + 1
			WHERE name = ? AND version = CAST(? AS INTEGER)`, data, b.name, version)
	}
	if err != nil {
		return err
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return kv.ErrChanged
	}
	return nil
}

func (b *backend) Listen(ctx context.Context, ready, changed func()) error {
	if err := b.ensure(ctx); err != nil {
		return err
	}
	tick := time.NewTicker(b.poll)
	defer tick.Stop()
	ready()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
			changed()
		}
	}
}
