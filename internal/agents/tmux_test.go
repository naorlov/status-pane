package agents

import "testing"

func TestAProcessDescendsFromItsParentsParents(t *testing.T) {
	parents := map[int]int{30: 20, 20: 10, 10: 1, 40: 1}
	for _, c := range []struct {
		pid, ancestor int
		want          bool
	}{{30, 10, true}, {30, 30, true}, {40, 10, false}, {99, 10, false}} {
		if got := descendsFrom(c.pid, c.ancestor, parents); got != c.want {
			t.Errorf("descendsFrom(%d, %d) = %v", c.pid, c.ancestor, got)
		}
	}
}
