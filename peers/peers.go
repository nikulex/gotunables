// Package peers keeps the instances of an app in step with no database between them: every instance holds the
// settings itself, learns where the others are from a Discovery, and exchanges with them over their tunables API.
//
//	store := peers.New(peers.DNS("http://shop-headless:9090/"), peers.WithToken(token), peers.WithFile("tunables.json"))
//	t, err := tunables.New(Config{}, tunables.WithStore(store), tunables.WithToken(token))
//	defer t.Close()
//	go http.ListenAndServe(":9090", t.Handler()) // where the others reach this one, on a private network
//
// A change is saved here and sent to every instance at once. Each setting is kept with the time it was set, and of
// two the later one stays, so changes of different settings made at the same time are all kept, and every instance
// ends with the same. The instances also exchange everything they hold every few seconds, and when one starts:
// that is how one that was away catches up.
//
// What it does not give: a change is not confirmed by the others when the API answers, and one that has reached
// nobody is lost if the instance is gone for good (or keeps no file). The groups of a feature are one setting. Where
// there is a database that all instances use, a store on it (store/pg) is the stronger choice.
package peers

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/nikulex/gotunables"
)

const (
	defaultInterval = 10 * time.Second
	timeout         = 3 * time.Second // of one exchange with one instance
	maxBody         = 4 << 20
)

// Store is a tunables.Store (also a Watcher, an Updater and a Syncer) of settings shared among instances.
type Store struct {
	d        Discovery
	token    string
	client   *http.Client
	interval time.Duration
	file     tunables.Store // nil: in memory
	log      *slog.Logger
	node     string

	mu      sync.Mutex
	entries entries
	clock   int64 // the latest time seen: a change made here is after everything that was known here

	changed chan struct{} // something came from another instance
	dirty   chan struct{} // something was changed here
}

// Option configures New.
type Option func(*Store)

// WithToken is sent to the other instances: the one their tunables.WithToken asks for.
func WithToken(token string) Option { return func(s *Store) { s.token = token } }

// WithFile keeps what this instance holds in a file of its own, so that it is not lost when all instances restart.
func WithFile(path string) Option { return func(s *Store) { s.file = tunables.File(path) } }

// WithInterval sets how often everything is exchanged, besides at every change (default: 10s).
func WithInterval(d time.Duration) Option { return func(s *Store) { s.interval = d } }

// WithClient sets the HTTP client that reaches the other instances (TLS, a proxy).
func WithClient(c *http.Client) Option { return func(s *Store) { s.client = c } }

// WithLogger sets the logger (default: slog.Default()).
func WithLogger(l *slog.Logger) Option { return func(s *Store) { s.log = l } }

// New returns a Store that shares the settings with the instances d finds. Every instance needs one of its own.
func New(d Discovery, opts ...Option) *Store {
	s := &Store{d: d, client: http.DefaultClient, interval: defaultInterval, log: slog.Default(), node: rand.Text(),
		entries: entries{}, changed: make(chan struct{}, 1), dirty: make(chan struct{}, 1)}
	for _, o := range opts {
		o(s)
	}
	return s
}

// Load puts what is held onto dst (a *T holding the defaults).
func (s *Store) Load(dst any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.entries.apply(dst, s.log)
}

// Update loads onto dst, calls change, and keeps the settings that change made different.
func (s *Store) Update(dst any, change func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.entries.apply(dst, s.log); err != nil {
		return err
	}
	before, err := encode(dst)
	if err != nil {
		return err
	}
	if err := change(); err != nil {
		return err
	}
	after, err := encode(dst)
	if err != nil {
		return err
	}
	return s.keep(before, after)
}

// Save keeps the settings of src that differ from what is held. A change goes through Update.
func (s *Store) Save(src any) error {
	after, err := encode(src)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	held := map[string]json.RawMessage{}
	for k, e := range s.entries {
		held[k] = e.Value
	}
	return s.keep(held, after)
}

// keep stamps what differs, writes it down and has it sent. s.mu is held.
func (s *Store) keep(before, after map[string]json.RawMessage) error {
	next := maps.Clone(s.entries)
	now := max(time.Now().UnixNano(), s.clock+1)
	changed := false
	for k, v := range after {
		if !same(before[k], v) {
			next[k] = entry{Value: v, At: now, Node: s.node}
			changed = true
		}
	}
	if !changed {
		return nil
	}
	if err := s.write(next); err != nil {
		return err
	}
	s.entries, s.clock = next, now
	signal(s.dirty)
	return nil
}

func (s *Store) write(es entries) error {
	if s.file == nil {
		return nil
	}
	return s.file.Save(&es)
}

// merge takes from another instance the settings that are later than the ones held.
func (s *Store) merge(in entries) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := maps.Clone(s.entries)
	changed := false
	for k, e := range in {
		var v bytes.Buffer // the same bytes as encode gives, whatever the way it came
		if err := json.Compact(&v, e.Value); err != nil {
			return fmt.Errorf("peers: the value of %q: %w", k, err)
		}
		e.Value = v.Bytes()
		s.clock = max(s.clock, e.At)
		if held, ok := next[k]; ok && !e.after(held) {
			continue
		}
		next[k] = e
		changed = true
	}
	if !changed {
		return nil
	}
	s.entries = next
	signal(s.changed)
	return s.write(next) // after the settings are taken: they are good even when the disk is not
}

func signal(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default: // one is waiting already
	}
}

// Watch reads the file, asks the other instances for what they hold, and from then on exchanges with them.
func (s *Store) Watch(onChange func()) (stop func(), err error) {
	if s.file != nil {
		kept := entries{}
		if err := s.file.Load(&kept); err != nil {
			return nil, fmt.Errorf("peers: %w", err)
		}
		if err := s.merge(kept); err != nil {
			return nil, err
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.round(ctx) // before the first Load, so the program starts with the current settings

	var wg sync.WaitGroup
	wg.Add(2)
	go func() { // sends
		defer wg.Done()
		tick := time.NewTicker(s.interval)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-s.dirty:
			case <-tick.C:
			}
			s.round(ctx)
		}
	}()
	go func() { // tells: apart from the sending, so a slow instance does not hold back what came
		defer wg.Done()
		for {
			select {
			case <-ctx.Done():
				return
			case <-s.changed:
				onChange()
			}
		}
	}()
	return func() {
		cancel()
		wg.Wait()
	}, nil
}

// round exchanges with every instance. One that cannot be reached is left for the next round.
func (s *Store) round(ctx context.Context) {
	find, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	urls, err := s.d.Peers(find)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Warn("peers: cannot find the instances", "error", err)
		}
		return
	}
	var wg sync.WaitGroup
	for _, u := range urls {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := s.exchange(ctx, u); err != nil && ctx.Err() == nil {
				s.log.Warn("peers: exchange failed", "peer", u, "error", err)
			}
		}()
	}
	wg.Wait()
}

// message is what two instances send each other.
type message struct {
	Entries entries `json:"entries"`
}

func (s *Store) message() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return json.Marshal(message{s.entries})
}

// exchange gives an instance what is held here and takes what it holds after that.
func (s *Store) exchange(ctx context.Context, base string) (err error) {
	body, err := s.message()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/sync", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if s.token != "" {
		req.Header.Set("Authorization", "Bearer "+s.token)
	}
	res, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s", res.Status)
	}
	var m message
	if err := json.NewDecoder(http.MaxBytesReader(nil, res.Body, maxBody)).Decode(&m); err != nil {
		return err
	}
	return s.merge(m.Entries)
}

// ServeSync answers the exchange of another instance. The Handler of the Tunables serves it at POST /sync.
func (s *Store) ServeSync(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		http.Error(w, "Content-Type must be application/json", http.StatusUnsupportedMediaType)
		return
	}
	var m message
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&m); err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	if err := s.merge(m.Entries); err != nil {
		s.log.Error("peers: cannot keep what came", "error", err)
		http.Error(w, "could not keep the settings", http.StatusInternalServerError)
		return
	}
	body, err := s.message()
	if err != nil {
		s.log.Error("peers: cannot answer", "error", err)
		http.Error(w, "could not answer", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if _, err := w.Write(body); err != nil {
		s.log.Warn("peers: write the answer", "error", err)
	}
}
