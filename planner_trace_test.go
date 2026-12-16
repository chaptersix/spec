package scheduler

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	schedulepb "go.temporal.io/api/schedule/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
)

// State projected from Quint ITF. Regenerate with python3 checks/trace_planner.py.
type plannerTraceState struct {
	Op                                        string
	Now, Revision, Checkpoint, Accepted, Last int
	Pending                                   []int
}

func TestQuintPlannerTraces(t *testing.T) {
	for _, slots := range []int{0, 4} {
		t.Run(fmt.Sprintf("slots=%d", slots), func(t *testing.T) { checkPlannerTraces(t, slots) })
	}
}
func checkPlannerTraces(t *testing.T, slots int) {
	data, err := os.ReadFile("testdata/planner.json")
	if err != nil {
		t.Fatal(err)
	}
	var traces [][]plannerTraceState
	if err = json.Unmarshal(data, &traces); err != nil {
		t.Fatal(err)
	}
	// Seed 653 puts every real FarmHash draw in the last allowed whole
	// second, as in Planner.qnt. Keep exact milliseconds to catch drift.
	const seed = "653"
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	tick := func(n int) time.Time { return base.Add(time.Duration(n) * time.Second) }
	actualMS := map[int]int{0: 2584, 5: 7237, 8: 11968, 1: 3651, 4: 5004, 6: 8089, 9: 12485}
	result := func(t *testing.T, n int) GetNextTimeResult {
		ms, ok := actualMS[n]
		if !ok {
			t.Fatalf("unknown model nominal %d", n)
		}
		return GetNextTimeResult{Nominal: tick(n), Next: base.Add(time.Duration(ms) * time.Millisecond)}
	}
	specs := []*schedulepb.ScheduleSpec{
		{CronString: []string{"0,3,5,8 0 0 1 1 * 2026"}, ExcludeCalendar: []*schedulepb.CalendarSpec{{Second: "3"}}, Jitter: durationpb.New(4 * time.Second)},
		{CronString: []string{"1,4,6,9 0 0 1 1 * 2026"}, Jitter: durationpb.New(4 * time.Second)},
	}
	fired := map[int]bool{}
	for i, trace := range traces {
		if len(trace) == 0 || trace[0].Op != "init" {
			t.Fatalf("trace %d must start at init", i)
		}
		for _, state := range trace {
			fired[state.Last] = true
		}
		for _, borrowed := range []bool{false, true} {
			t.Run(fmt.Sprintf("trace%d/borrowed=%v", i, borrowed), func(t *testing.T) {
				rev, accepted, last := 0, 0, -1
				restore := func(cursor time.Time) *Planner {
					p, err := newPlanner(specs[rev], seed, cursor, borrowed)
					if err != nil {
						t.Fatal(err)
					}
					if slots > 0 {
						p.SetSeekCacheSize(slots)
					}
					return p
				}
				p := restore(tick(-1))
				for k, state := range trace {
					// A tick includes its entire second. Updates use the nominal
					// boundary, while queries include every draw in this tick.
					through := tick(state.Now + 1).Add(-time.Nanosecond)
					before := p.Cursor()
					switch state.Op {
					case "init":
						if k != 0 {
							t.Fatal("unexpected init")
						}
					case "change", "patch":
						if state.Op == "change" {
							rev = 1 - rev
						}
						if err := p.Update(proto.CloneOf(specs[rev]), tick(state.Now)); err != nil {
							t.Fatal(err)
						}
					case "restore":
						p = restore(before)
					case "wake", "retry", "abort":
						got, err := p.Advance(through, 1)
						var want []GetNextTimeResult
						if pending := trace[k-1].Pending; len(pending) > 0 && !result(t, pending[0]).Next.After(through) {
							want = []GetNextTimeResult{result(t, pending[0])}
						}
						if err != nil || !slices.Equal(got, want) {
							t.Fatalf("step %d %s got %v want %v err %v", k, state.Op, got, want, err)
						}
						if state.Op == "abort" {
							p = restore(before)
						} else if len(got) > 0 {
							accepted++
							last = int(got[0].Next.Unix() - base.Unix())

							if !p.Cursor().Equal(got[0].Next) {
								t.Fatalf("step %d lost fractional cursor", k)
							}
						}
					default:
						t.Fatalf("unknown operation %q", state.Op)
					}
					var want []GetNextTimeResult
					for _, n := range state.Pending {
						if r := result(t, n); r.Next.After(through) {
							want = append(want, r)
						}
					}
					if (slots == 0) != (p.cache == nil) {
						t.Fatalf("step %d changed seek cache policy", k)
					}
					single, err := p.Preview(through, 1)
					if err != nil || !slices.Equal(single, want[:min(1, len(want))]) {
						t.Fatalf("step %d single preview %v want first of %v err %v", k, single, want, err)
					}
					got, err := p.Preview(through, 5)
					cursor := int(p.Cursor().Unix() - base.Unix())
					if rev != state.Revision || accepted != state.Accepted || last != state.Last || cursor != state.Checkpoint || err != nil || !slices.Equal(got, want) {
						t.Fatalf("step %d model %+v got revision %d accepted %d last %d cursor %d preview %v want %v err %v", k, state, rev, accepted, last, cursor, got, want, err)
					}
				}
			})
		}
	}
	for _, ms := range actualMS {
		if !fired[ms/1000] {
			t.Errorf("missing Quint trace for fire at %dms", ms)
		}
	}
}

func TestPlannerDefaultTraversal(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	p, err := NewPlanner(&schedulepb.ScheduleSpec{CronString: []string{"@every 5m", "0 9 * * MON"}}, "seed", start)
	if err != nil {
		t.Fatal(err)
	}
	if it := p.traversal(start, false); it.cache != nil || it.heads != nil {
		t.Fatal("single read allocated reusable search state")
	}
	if it := p.traversal(start, true); it.cache != nil || len(it.heads) != 2 {
		t.Fatal("batch should reuse only its two source heads")
	}
	p.SetSeekCacheSize(4)
	if it := p.traversal(start, true); it.cache == nil || it.heads != nil {
		t.Fatal("explicit seek cache should replace source heads")
	}
	p.SetSeekCacheSize(0)
	if it := p.traversal(start, true); it.cache != nil || len(it.heads) != 2 {
		t.Fatal("disabling cache should restore forward traversal")
	}
}
