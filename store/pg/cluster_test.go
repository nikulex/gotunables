package pg

import (
	"testing"

	"github.com/nikulex/gotunables"
	"github.com/nikulex/gotunables/internal/cluster"
)

func TestInstances(t *testing.T) {
	cluster.Run(t, func(t *testing.T) *cluster.Cluster {
		name := uniqueName(t, open(t))
		return cluster.New(t, func(*cluster.Cluster, string, string) tunables.Store { return New(open(t), name) })
	})
}

func TestOutage(t *testing.T) {
	cluster.Outage(t, func(t *testing.T) *cluster.Cluster {
		name := uniqueName(t, open(t))
		return cluster.New(t, func(*cluster.Cluster, string, string) tunables.Store { return New(open(t), name) })
	})
}
