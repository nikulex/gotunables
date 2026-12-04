package pg

import (
	"testing"

	"github.com/nikulex/gotunables"
	"github.com/nikulex/gotunables/internal/cluster"
)

// Instances of an app on one database, each with a pool of its own.
func TestInstances(t *testing.T) {
	cluster.Run(t, func(t *testing.T) *cluster.Cluster {
		name := uniqueName(t, open(t))
		return cluster.New(t, func(*cluster.Cluster, string, string) tunables.Store { return New(open(t), name) })
	})
}

// The same instances while the database is restarted.
func TestOutage(t *testing.T) {
	cluster.Outage(t, func(t *testing.T) *cluster.Cluster {
		name := uniqueName(t, open(t))
		return cluster.New(t, func(*cluster.Cluster, string, string) tunables.Store { return New(open(t), name) })
	})
}
