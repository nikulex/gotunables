package cluster

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"
)

const (
	// down is how long the server stays away.
	down = 10 * time.Second
	// recovery is how long it may take to be back at work: it includes the start of the server and the longest wait
	// before a watching is taken up again.
	recovery = 90 * time.Second
)

// Outage is what the instances have to do when the server of their store goes away and comes back. TUNABLES_STOP and
// TUNABLES_START are the shell commands that do it, e.g. "docker stop name"; skipped without them.
func Outage(t *testing.T, fresh func(t *testing.T) *Cluster) {
	stop, start := os.Getenv("TUNABLES_STOP"), os.Getenv("TUNABLES_START")
	if stop == "" || start == "" {
		t.Skip("TUNABLES_STOP and TUNABLES_START are not set")
	}
	run := func(command string) {
		t.Helper()
		if out, err := exec.Command("sh", "-c", command).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v: %s", command, err, out)
		}
	}
	c := fresh(t)
	all := []*Instance{c.Boot("a"), c.Boot("b"), c.Boot("c")}
	c.Put(all[0], "limit", 11)
	c.Everywhere("limit", "11")

	run(stop)
	started := false
	t.Cleanup(func() { // the next test needs the server
		if !started {
			run(start)
		}
	})
	if err := c.TryPut(all[0], "limit", 12); err == nil {
		t.Error("a change is accepted while it cannot be saved")
	}
	time.Sleep(down)
	for _, i := range all {
		if got := i.Live.Get().Limit; got != 11 {
			t.Errorf("%s reads %d while the server is away, want the last known 11", i.Name, got)
		}
	}
	run(start)
	started = true
	back := time.Now()

	// written as soon as the server takes it, likely before every instance watches again
	c.within(recovery, func() error { return c.TryPut(all[1], "limit", 13) })
	t.Logf("a change is saved %v after the start", time.Since(back).Round(100*time.Millisecond))
	c.within(recovery, func() error { return c.all("limit", "13") })
	t.Logf("every instance has it %v after the start", time.Since(back).Round(100*time.Millisecond))

	c.Put(all[2], "title", "back")
	c.within(recovery, func() error { return c.all("title", `"back"`) })
	if got := c.Boot("d").Live.Get().Limit; got != 13 {
		t.Errorf("a new instance starts with limit %d, want 13", got)
	}
}

func (c *Cluster) all(key, want string) error {
	var errs []error
	for _, i := range c.Instances() {
		got, err := c.Value(i, key)
		if err == nil && got != want {
			err = fmt.Errorf("%s has %s = %s, want %s", i.Name, key, got, want)
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (c *Cluster) within(limit time.Duration, check func() error) {
	c.t.Helper()
	deadline := time.Now().Add(limit)
	for {
		err := check()
		if err == nil {
			return
		}
		if time.Now().After(deadline) {
			c.t.Fatalf("not within %v: %v", limit, err)
		}
		time.Sleep(200 * time.Millisecond)
	}
}
