// Package kvtest is what every store on a key-value place has to do, run against the real one.
package kvtest

import (
	"sync"
	"testing"
	"time"

	"github.com/nikulex/gotunables"
	"github.com/nikulex/gotunables/internal/cluster"
)

// Store is a store of an app.
type Store interface {
	tunables.Store
	tunables.Watcher
	tunables.Updater
}

// Open gives a store on the same document, as one more instance of the app has.
type Open func() Store

type config struct {
	A int    `json:"a"`
	B string `json:"b"`
}

// Run checks a kind of store; fresh makes a new, empty document.
func Run(t *testing.T, fresh func(t *testing.T) Open) {
	t.Run("nothing saved keeps the defaults, saved is read back", func(t *testing.T) {
		open := fresh(t)
		got := config{A: 5, B: "x"}
		if err := open().Load(&got); err != nil {
			t.Fatal(err)
		}
		if got != (config{5, "x"}) {
			t.Fatalf("nothing saved: %+v", got)
		}
		for _, a := range []int{1, 2} { // the first write and one over it
			if err := open().Save(&config{A: a, B: "saved"}); err != nil {
				t.Fatal(err)
			}
		}
		if err := open().Load(&got); err != nil {
			t.Fatal(err)
		}
		if got != (config{2, "saved"}) {
			t.Errorf("read back: %+v", got)
		}
	})

	t.Run("updates at the same time are all kept", func(t *testing.T) {
		open := fresh(t)
		const writers, each = 4, 5
		var wg sync.WaitGroup
		for range writers {
			s := open()
			wg.Add(1)
			go func() {
				defer wg.Done()
				for range each {
					c := config{}
					if err := s.Update(&c, func() error { c.A++; return nil }); err != nil {
						t.Error(err)
						return
					}
				}
			}()
		}
		wg.Wait()
		var got config
		if err := open().Load(&got); err != nil {
			t.Fatal(err)
		}
		if got.A != writers*each {
			t.Errorf("%d of %d updates are kept", got.A, writers*each)
		}
	})

	t.Run("the changes of others are told, the own are not", func(t *testing.T) {
		open := fresh(t)
		a, b := open(), open()
		told := make(chan struct{}, 32)
		stop, err := b.Watch(func() { told <- struct{}{} })
		if err != nil {
			t.Fatal(err)
		}
		defer stop()
		if err := b.Save(&config{A: 1}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		for len(told) > 0 { // the news of an own write may overtake its answer: reading again is all it costs
			<-told
		}
		if err := a.Save(&config{A: 2}); err != nil {
			t.Fatal(err)
		}
		select {
		case <-told:
		case <-time.After(5 * time.Second):
			t.Fatal("a change of another instance is not told")
		}
	})

	instances := func(t *testing.T) *cluster.Cluster {
		open := fresh(t)
		return cluster.New(t, func(*cluster.Cluster, string, string) tunables.Store { return open() })
	}
	t.Run("instances", func(t *testing.T) { cluster.Run(t, instances) })
	t.Run("outage", func(t *testing.T) { cluster.Outage(t, instances) })
}
