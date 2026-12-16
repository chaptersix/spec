package scheduler

import (
	schedulepb "go.temporal.io/api/schedule/v1"
	"google.golang.org/protobuf/proto"
	"time"
)

// Planner retains one compiled spec and the actual time of the last consumed
// occurrence. A single owner must serialize its calls. Reconstruct the planner
// with the persisted cursor when resuming a batch. By default, traversal
// state lives only for the current call. Seek caching requires explicit opt-in.
type Planner struct {
	borrowed bool
	spec     *CompiledSpec
	seed     string
	cursor   time.Time
	cache    *SeekCache
}

func NewPlanner(input *schedulepb.ScheduleSpec, seed string, cursor time.Time) (*Planner, error) {
	return newPlanner(input, seed, cursor, false)
}

// NewBorrowedPlanner never clones the customer's spec. All inputs, including
// later updates, must be immutable for as long as the planner uses them.
func NewBorrowedPlanner(input *schedulepb.ScheduleSpec, seed string, cursor time.Time) (*Planner, error) {
	return newPlanner(input, seed, cursor, true)
}
func newPlanner(input *schedulepb.ScheduleSpec, seed string, cursor time.Time, borrowed bool) (*Planner, error) {
	cs, err := Compile(input)
	if err != nil {
		return nil, err
	}
	if !borrowed {
		cs.spec = proto.CloneOf(input)
	}
	return &Planner{borrowed: borrowed, spec: cs, seed: seed, cursor: cursor}, nil
}

// Update preserves pending jitter across unchanged requests. A different spec
// becomes effective after the later of effective and the existing cursor.
// Reconstruct explicitly to refresh named zone data without changing the spec.
func (p *Planner) Update(input *schedulepb.ScheduleSpec, effective time.Time) error {
	if proto.Equal(input, p.spec.Original()) {
		return nil
	}
	next, err := newPlanner(input, p.seed, p.cursor, p.borrowed)
	if err != nil {
		return err
	}
	if effective.After(next.cursor) {
		next.cursor = effective
	}
	if p.cache != nil {
		next.SetSeekCacheSize(cap(p.cache.entries))
	}
	*p = *next
	return nil
}

func (p *Planner) Cursor() time.Time { return p.cursor }

// SetSeekCacheSize enables reuse across overlapping previews and advances.
// Changing the size clears cached results. Nonpositive sizes disable reuse.
func (p *Planner) SetSeekCacheSize(slots int) {
	p.cache = nil
	if slots > 0 {
		p.cache = p.spec.NewSeekCache(slots)
	}
}

// Single reads use the same evaluator without allocating per-source heads.
// Keep the iterator local so forward batches can reuse heads and jitter scratch.
func (p *Planner) traversal(after time.Time, batch bool) Iterator {
	it := p.spec.traversal(p.seed, after, batch && p.cache == nil)
	it.cache = p.cache
	return it
}

// Preview walks from the consumed cursor so a still-pending jittered occurrence
// remains visible even after its nominal time.
func (p *Planner) Preview(now time.Time, count int) ([]GetNextTimeResult, error) {
	// A nominal earlier than now minus maximum jitter cannot still be pending.
	after := p.cursor
	if lower := now.Add(-max(time.Duration(0), p.spec.spec.Jitter.AsDuration())); lower.After(after) {
		after = lower
	}
	// Even a one-result preview may have to walk past elapsed jittered fires.
	it := p.traversal(after, count > 1 || (count == 1 && after.Before(now)))
	var out []GetNextTimeResult
	for len(out) < count {
		r, err := it.Next()
		if err != nil {
			return nil, err
		}
		if r.Next.IsZero() {
			break
		}
		if r.Next.After(now) {
			out = append(out, r)
		}
	}
	return out, nil
}

// Advance consumes up to count results through an inclusive actual-time bound.
// A failed batch leaves the cursor unchanged. Use a separate planner for backfills.
func (p *Planner) Advance(end time.Time, count int) ([]GetNextTimeResult, error) {
	it := p.traversal(p.cursor, count > 1)
	var out []GetNextTimeResult
	for len(out) < count {
		r, err := it.Next()
		if err != nil {
			return nil, err
		}
		if r.Next.IsZero() || r.Next.After(end) {
			break
		}
		out = append(out, r)
	}
	if len(out) > 0 {
		p.cursor = out[len(out)-1].Next
	}
	return out, nil
}
