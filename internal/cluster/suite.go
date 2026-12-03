package cluster

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
)

// Run is what any way of keeping instances in step has to do. fresh gives an empty cluster.
func Run(t *testing.T, fresh func(t *testing.T) *Cluster) {
	boot := func(t *testing.T) (*Cluster, []*Instance) {
		c := fresh(t)
		return c, []*Instance{c.Boot("a"), c.Boot("b"), c.Boot("c")}
	}

	t.Run("a change on any instance reaches all of them", func(t *testing.T) {
		c, all := boot(t)
		for n, i := range all {
			c.Put(i, "limit", 100+n)
			c.Everywhere("limit", fmt.Sprint(100+n))
		}
		c.Put(all[0], "title", "market")
		c.Put(all[1], "open", false)
		c.Put(all[2], "admins", []int{3, 1})
		c.Put(all[0], "origins", []string{"z"})
		c.Everywhere("title", `"market"`)
		c.Everywhere("open", "false")
		c.Everywhere("admins", "[1,3]")
		c.Everywhere("origins", `["z"]`)
		c.Eventually(func() error { // what the program reads, not only what the API tells
			for _, i := range all {
				if s := i.Live.Get(); s.Limit != 102 || s.Title != "market" || s.Open || !s.Admins.Has(3) {
					return fmt.Errorf("%s: Get() is behind: %+v", i.Name, s)
				}
			}
			return nil
		})
	})

	t.Run("a reset reaches all of them", func(t *testing.T) {
		c, all := boot(t)
		c.Put(all[0], "limit", 7)
		c.Put(all[0], "origins", []string{"z"})
		c.Everywhere("origins", `["z"]`)
		c.Reset(all[1], "limit")
		c.Reset(all[2], "origins")
		c.Everywhere("limit", "10")
		c.Everywhere("origins", `["a","b"]`)
	})

	t.Run("a feature and its groups", func(t *testing.T) {
		c, all := boot(t)
		c.Put(all[0], "checkout.enabled", true)
		c.Put(all[1], "checkout.groups", []map[string]any{{"id": "beta", "name": "Beta", "targeting": map[string]any{"user": map[string]any{"include": []int{7}}}}})
		c.Everywhere("checkout.enabled", "true")
		c.Eventually(func() error {
			for _, i := range all {
				f := i.Live.Get().Checkout
				if !f.Enabled || len(f.Groups) != 1 || !f.Groups[0].Targeting.User.Include.Has(7) {
					return fmt.Errorf("%s: the feature is behind: %+v", i.Name, f)
				}
			}
			return nil
		})
	})

	t.Run("an instance that starts later has the current settings", func(t *testing.T) {
		c, all := boot(t)
		c.Put(all[0], "limit", 55)
		c.Everywhere("limit", "55")
		late := c.Boot("d")
		if got := late.Live.Get().Limit; got != 55 {
			t.Errorf("a new instance starts with limit %d, want 55", got)
		}
	})

	t.Run("an instance that was down catches up", func(t *testing.T) {
		c, all := boot(t)
		c.Put(all[2], "title", "before")
		c.Everywhere("title", `"before"`)
		c.Stop(all[2])
		c.Put(all[0], "title", "after")
		c.Everywhere("title", `"after"`)
		if got := c.Boot("c").Live.Get().Title; got != "after" {
			t.Errorf("a restarted instance has title %q, want after", got)
		}
		c.Everywhere("title", `"after"`)
	})

	t.Run("changes of different settings at the same time are all kept", func(t *testing.T) {
		c, all := boot(t)
		for round := 1; round <= 20; round++ {
			title := fmt.Sprintf("round-%d", round)
			changes := []struct {
				key   string
				value any
			}{{"title", title}, {"limit", round}, {"admins", []int{round}}}
			errs := make([]error, len(changes))
			var wg sync.WaitGroup
			for n, ch := range changes {
				wg.Add(1)
				go func() {
					defer wg.Done()
					errs[n] = c.TryPut(all[n], ch.key, ch.value)
				}()
			}
			wg.Wait()
			if err := errors.Join(errs...); err != nil {
				t.Fatal(err)
			}
			c.Everywhere("title", `"`+title+`"`)
			c.Everywhere("limit", fmt.Sprint(round))
			c.Everywhere("admins", fmt.Sprintf("[%d]", round))
		}
	})

	t.Run("changes of one setting at the same time end the same everywhere", func(t *testing.T) {
		c, all := boot(t)
		errs := make([]error, len(all))
		var wg sync.WaitGroup
		for n, i := range all {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for k := range 10 {
					if err := c.TryPut(i, "title", fmt.Sprintf("%s-%d", i.Name, k)); err != nil {
						errs[n] = err
						return
					}
				}
			}()
		}
		wg.Wait()
		if err := errors.Join(errs...); err != nil {
			t.Fatal(err)
		}
		c.Eventually(func() error {
			var seen []string
			for _, i := range all {
				v, err := c.Value(i, "title")
				if err != nil {
					return err
				}
				seen = append(seen, v)
			}
			if seen[0] != seen[1] || seen[0] != seen[2] || !strings.HasSuffix(seen[0], `-9"`) {
				return fmt.Errorf("the instances differ, or kept an old write: %v", seen)
			}
			return nil
		})
	})
}
