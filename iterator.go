package scheduler

import (
	"context"
	"time"
)

// Iterator owns the mutable state of one forward traversal. Use a new iterator
// after a seek or spec change. Distinct iterators can share a CompiledSpec.
type Iterator struct {
	spec        *CompiledSpec
	cache       *SeekCache
	seed        string
	after       time.Time
	heads       []int64
	jitterBuf   []byte
	initialized bool
	done        bool
}

func (cs *CompiledSpec) Iterator(seed string, after time.Time) *Iterator {
	it := cs.traversal(seed, after, true)
	return &it
}

func (cs *CompiledSpec) traversal(seed string, after time.Time, batch bool) Iterator {
	it := Iterator{spec: cs, seed: seed, after: after}
	if n := len(cs.calendar) + len(cs.intervals); batch && n > 1 {
		it.heads = make([]int64, n)
	}
	return it
}

func (it *Iterator) Next() (GetNextTimeResult, error) {
	if it.done {
		return GetNextTimeResult{}, nil
	}
	if it.cache != nil {
		return it.NextContext(context.Background())
	}
	r, err := it.spec.getNextTime(nil, it.seed, it.after, it)
	return it.finish(r, err)
}

// NextContext leaves the cursor retryable on cancellation. As with Next,
// a single iterator must only be advanced by one caller at a time.
func (it *Iterator) NextContext(ctx context.Context) (GetNextTimeResult, error) {
	if it.done {
		return GetNextTimeResult{}, nil
	}
	var r GetNextTimeResult
	var err error
	if it.cache != nil {
		r, err = it.cache.SeekContext(ctx, it.after, it.seed)
	} else {
		r, err = it.spec.lookupContext(ctx, it.seed, it.after, it)
	}
	if err != nil && ctx.Err() != nil {
		// A canceled raw search may have refreshed only some cached heads.
		it.initialized = false
		return r, err
	}
	return it.finish(r, err)
}

func (it *Iterator) finish(r GetNextTimeResult, err error) (GetNextTimeResult, error) {
	if err != nil || r.Next.IsZero() {
		it.done = true
	} else {
		it.after = r.Next
	}
	return r, err
}
