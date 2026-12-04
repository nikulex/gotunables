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

const Timeout = 5 * time.Second

const initialBackoff = 200 * time.Millisecond

var ErrChanged = errors.New("changed by somebody else")

type Backend interface {
	Get(ctx context.Context) (data []byte, version string, err error)
	Put(ctx context.Context, data []byte, version string) error
	Listen(ctx context.Context, ready, changed func()) error
}

type Config struct {
	Marshal   func(any) ([]byte, error)
	Unmarshal func([]byte, any) error
}

func Defaults() Config {
	return Config{Marshal: json.Marshal, Unmarshal: json.Unmarshal}
}

type Store struct {
	backend Backend
	what    string
	config  Config

	mu   sync.Mutex
	seen []byte
}

func New(what string, backend Backend, config Config) *Store {
	return &Store{backend: backend, what: what, config: config}
}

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

func (s *Store) Update(dst any, change func() error) error {
	blank, err := s.config.Marshal(dst)
	if err != nil {
		return err
	}
	return s.retry(func(ctx context.Context, attempt int) error {
		if attempt > 0 {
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

func (s *Store) Watch(onChange func()) (stop func(), err error) {
	ctx, cancel := context.WithCancel(context.Background())
	first := make(chan error, 1)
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
					changed()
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
