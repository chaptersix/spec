// Package work provides counters for serial search regression tests.
// The compiler removes calls in ordinary builds.
package work

import "sync/atomic"

type Counter struct{ value atomic.Int64 }

func (c *Counter) Add(n int64) {
	if Enabled {
		c.value.Add(n)
	}
}

func (c *Counter) Take() int64 { return c.value.Swap(0) }

var Months, Transitions, Days, Cycles, Rejected Counter
