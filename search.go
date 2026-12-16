package scheduler

import (
	"context"
	"errors"
	"iter"
	"time"
)

// Search retains one exclusive lookup, including any unfinished calendar or
// jitter lookahead. Use one owner and defer Close if abandoning before completion.
type Search struct {
	next      func() (struct{}, bool)
	stop      func()
	ctx       context.Context
	remaining int
	result    GetNextTimeResult
	err       error
	done      bool
}

// Search starts a resumable lookup. Dynamic iteration policy is sampled once
// on the first live slice. Create a new search if the plan or policy changes.
func (cs *CompiledSpec) Search(seed string, after time.Time) *Search {
	s := new(Search)
	// Pull suspends the ordinary evaluator on its own stack. No code runs
	// between calls and nested loops retain their exact position on yield.
	s.next, s.stop = iter.Pull(func(yield func(struct{}) bool) {
		closed := false
		checkpoint := func() bool {
			if closed {
				return true
			}
			if s.remaining == 0 || s.ctx.Err() != nil {
				if !yield(struct{}{}) {
					closed = true
					return true
				}
			}
			if s.remaining > 0 {
				s.remaining--
			}
			return false
		}
		s.result, s.err = cs.getNextTime(checkpoint, seed, after, nil)
	})
	return s
}

// Search binds a resumable lookup to the document's immutable plan.
func (d *Document) Search(seed string, after time.Time) *Search { return d.plan.Search(seed, after) }

// Resume runs until completion or cancellation. When done is false, retry
// with a fresh context. A completed lookup is idempotent, including errors
// and exhaustion (zero times, possibly with a warning).
func (s *Search) Resume(ctx context.Context) (result GetNextTimeResult, done bool, err error) {
	return s.resume(ctx, -1)
}

// Step permits at most budget evaluator checkpoints. A nonpositive budget
// does no work. Suspension returns no partial result and done=false, with
// ctx.Err() on cancellation or nil on budget exhaustion.
func (s *Search) Step(ctx context.Context, budget int) (GetNextTimeResult, bool, error) {
	return s.resume(ctx, max(0, budget))
}

func (s *Search) resume(ctx context.Context, budget int) (GetNextTimeResult, bool, error) {
	if s.done {
		return s.result, true, s.err
	}
	if budget == 0 || ctx.Err() != nil {
		return GetNextTimeResult{}, false, ctx.Err()
	}
	s.ctx, s.remaining = ctx, budget
	_, paused := s.next()
	s.ctx = nil
	if !paused {
		s.next, s.stop = nil, nil
		s.done = true
	}
	if paused || ctx.Err() != nil {
		return GetNextTimeResult{}, false, ctx.Err()
	}
	return s.result, true, s.err
}

// ErrSearchClosed indicates that an incomplete search was discarded.
var ErrSearchClosed = errors.New("scheduler search closed")

// Close releases a suspended evaluator. It is safe to call repeatedly.
func (s *Search) Close() {
	if s.stop != nil {
		s.stop()
		s.next, s.stop = nil, nil
		s.done = true
		s.result, s.err = GetNextTimeResult{}, ErrSearchClosed
	}
}
