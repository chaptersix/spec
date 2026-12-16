package scheduler

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	schedulepb "go.temporal.io/api/schedule/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
)

// Mirror Planner.qnt's two finite schedules. Use the production jitter draw
// with independently specified caps. No calendar search in the reference.
func TestPlannerLedger(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	tick := func(n int) time.Time { return base.Add(time.Duration(n) * time.Second) }
	specs := []*schedulepb.ScheduleSpec{
		{CronString: []string{"0,3,5,8 0 0 1 1 * 2026"}, ExcludeCalendar: []*schedulepb.CalendarSpec{{Second: "3"}}, Jitter: durationpb.New(4 * time.Second)},
		{CronString: []string{"1,4,6,9 0 0 1 1 * 2026"}, Jitter: durationpb.New(4 * time.Second)},
	}
	const seed = "planner"
	var ledger [2][]GetNextTimeResult
	for v, pairs := range [][][2]int{{{0, 3}, {5, 3}, {8, 4}}, {{1, 3}, {4, 2}, {6, 3}, {9, 4}}} {
		for _, pair := range pairs {
			n := tick(pair[0])
			fire := new(CompiledSpec).addJitter(seed, n, time.Duration(pair[1])*time.Second, nil)
			ledger[v] = append(ledger[v], GetNextTimeResult{Nominal: n, Next: fire})
		}
	}
	rng := rand.New(rand.NewPCG(44, 1))
	for trial := range 200 {
		v, now, checkpoint := 0, 0, tick(-1)
		pending := ledger[v]
		construct := func() *Planner {
			p, err := newPlanner(specs[v], seed, checkpoint, trial%2 == 0)
			if err != nil {
				t.Fatal(err)
			}
			return p
		}
		p := construct()
		for step := range 20 {
			now = min(13, now+rng.IntN(3))
			at := tick(now)
			op := rng.IntN(6)
			switch op {
			case 0, 1, 2: // wake, retry, or abort after speculative evaluation
				got, err := p.Advance(at, 1)
				var want []GetNextTimeResult
				if len(pending) > 0 && !pending[0].Next.After(at) {
					want = pending[:1]
				}
				if err != nil || !slices.Equal(got, want) {
					t.Fatalf("%d/%d advance got %v want %v err %v", trial, step, got, want, err)
				}
				if op == 2 {
					p = construct()
				} else if len(want) > 0 {
					checkpoint = want[0].Next
					pending = pending[1:]
				}
			case 3:
				p = construct()
			case 4, 5:
				if op == 5 {
					v = 1 - v
					checkpoint = at
					pending = ledger[v]
					for len(pending) > 0 && !pending[0].Nominal.After(at) {
						pending = pending[1:]
					}
				}
				if err := p.Update(proto.CloneOf(specs[v]), at); err != nil {
					t.Fatal(err)
				}
			}
			want := pending
			for len(want) > 0 && !want[0].Next.After(at) {
				want = want[1:]
			}
			got, err := p.Preview(at, 5)
			if err != nil || !p.Cursor().Equal(checkpoint) || !slices.Equal(got, want) {
				t.Fatalf("%d/%d op %d cursor %v want %v preview %v want %v err %v", trial, step, op, p.Cursor(), checkpoint, got, want, err)
			}
		}
	}
}
