// Package kv is what the stores that keep the settings as one document in a key-value place have in common: a Store
// out of a Backend that can read the document, write it if nobody else did meanwhile, and tell when it changes.
package kv

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"reflect"
	"sync"
	"time"
)

// Timeout bounds every operation and the start of the watching: tunables.Store has no context.
const Timeout = 5 * time.Second

// initialBackoff is the first wait before listening again; it doubles up to 30s.
const initialBackoff = 200 * time.Millisecond

// ErrChanged is what Put answers when the document is no longer of the version given.
var ErrChanged = errors.New("changed by somebody else")

// Backend is a place that holds one document and tells its versions apart.
type Backend interface {
	// Get gives the document and its version; no data when there is none.
	Get(ctx context.Context) (data []byte, version string, err error)
	// Put writes data if the version is still the one Get gave, else it answers ErrChanged.
	Put(ctx context.Context, data []byte, version string) error
	// Listen calls ready once the changes from now on will be noticed (again after it lost and regained them), and
	// changed whenever the document may have changed. It returns when ctx ends or it cannot go on.
	Listen(ctx context.Context, ready, changed func()) error
}

// Config is what every such store can be told.
type Config struct {
	Marshal   func(any) ([]byte, error)
	Unmarshal func([]byte, any) error
}

// Defaults is JSON.
func Defaults() Config {
	return Config{Marshal: json.Marshal, Unmarshal: json.Unmarshal}
}

// Store implements tunables.Store, tunables.Watcher and tunables.Updater on a Backend.
type Store struct {
	backend Backend
	what    string // for errors and logs
	config  Config

	mu   sync.Mutex
	seen []byte // the document as it was last written or noticed here
}

// New returns a Store on the backend; what names it in errors.
func New(what string, backend Backend, config Config) *Store {
	return &Store{backend: backend, what: what, config: config}
}

// Load decodes the document onto dst. Nothing saved yet is not an error.
func (s *Store) Load(dst any) error {
	ctx, cancel := context.WithTimeout(context.Background(), Timeout)
	defer cancel()
	_, err := s.load(ctx, dst)
	return err
}

func (s *Store) load(ctx context.Context, dst any) (version string, err error) {
	data, version, err := s.backend.Get(ctx)
	if err != nil {
		return "", fmt.Errorf("%s: load: %w", s.what, err)
	}
	if len(data) == 0 {
		return version, nil
	}
	if err := s.config.Unmarshal(data, dst); err != nil {
		return "", fmt.Errorf("%s: parse: %w", s.what, err)
	}
	return version, nil
}

// Save writes src over whatever is there.
func (s *Store) Save(src any) error {
	data, err := s.config.Marshal(src)
	if err != nil {
		return err
	}
	return s.retry(func(ctx context.Context, _ int) error {
		_, version, err := s.backend.Get(ctx)
		if err != nil {
			return err
		}
		return s.put(ctx, data, version)
	})
}

// Update loads the document onto dst, calls change and saves dst. When somebody else writes in between, it starts
// over from what they wrote, so change may be called more than once.
func (s *Store) Update(dst any, change func() error) error {
	blank, err := s.config.Marshal(dst)
	if err != nil {
		return err
	}
	return s.retry(func(ctx context.Context, attempt int) error {
		if attempt > 0 { // dst as it was given: it holds what the last attempt loaded and changed
			reflect.ValueOf(dst).Elem().SetZero()
			if err := s.config.Unmarshal(blank, dst); err != nil {
				return err
			}
		}
		version, err := s.load(ctx, dst)
		if err != nil {
			return err
		}
		if err := change(); err != nil {
			return err
		}
		data, err := s.config.Marshal(dst)
		if err != nil {
			return err
		}
		return s.put(ctx, data, version)
	})
}

func (s *Store) put(ctx context.Context, data []byte, version string) error {
	if err := s.backend.Put(ctx, data, version); err != nil {
		if errors.Is(err, ErrChanged) {
			return err
		}
		return fmt.Errorf("%s: save: %w", s.what, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen = data
	return nil
}

// retry runs an attempt again, after a short random wait, for as long as others keep writing first.
func (s *Store) retry(attempt func(ctx context.Context, n int) error) error {
	ctx, cancel := context.WithTimeout(context.Background(), Timeout)
	defer cancel()
	for n := 0; ; n++ {
		err := attempt(ctx, n)
		if !errors.Is(err, ErrChanged) {
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%s: save: %w", s.what, err)
		case <-time.After(rand.N(time.Duration(min(n+1, 20)) * 5 * time.Millisecond)):
		}
	}
}

// Watch calls onChange after the changes of others. A lost watching is taken up again, from 200ms backing off to 30s.
func (s *Store) Watch(onChange func()) (stop func(), err error) {
	ctx, cancel := context.WithCancel(context.Background())
	first := make(chan error, 1) // nil once it listens, or why it cannot start
	done := make(chan struct{})

	go func() {
		defer close(done)
		started := false
		backoff := initialBackoff
		changed := func() {
			different, err := s.look(ctx)
			if err != nil {
				if ctx.Err() == nil {
					slog.Warn(s.what+": cannot read after a change", "error", err)
				}
				return
			}
			if different {
				onChange()
			}
		}
		for {
			err := s.backend.Listen(ctx, func() {
				backoff = initialBackoff
				if started {
					changed() // something may have been missed
					return
				}
				if _, err := s.look(ctx); err != nil {
					slog.Warn(s.what+": cannot read at the start of the watching", "error", err)
				}
				started = true
				first <- nil
			}, changed)
			if ctx.Err() != nil {
				return
			}
			if !started {
				first <- err
				return
			}
			slog.Warn(s.what+": the watching is lost, starting again", "error", err, "retry_in", backoff)
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			backoff = min(backoff*2, 30*time.Second)
		}
	}()

	halt := func() {
		cancel()
		<-done
	}
	select {
	case err := <-first:
		if err != nil {
			halt()
			return nil, fmt.Errorf("%s: watch: %w", s.what, err)
		}
		return halt, nil
	case <-time.After(Timeout):
		halt()
		return nil, fmt.Errorf("%s: timed out starting to watch", s.what)
	}
}

// look reads the document and tells whether it is other than the one last known here.
func (s *Store) look(ctx context.Context) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	data, _, err := s.backend.Get(ctx)
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if bytes.Equal(data, s.seen) {
		return false, nil
	}
	s.seen = data
	return true, nil
}
