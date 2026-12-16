package scheduler

import (
	"fmt"
	"math/bits"
	"slices"
	"testing"
	"time"

	schedulepb "go.temporal.io/api/schedule/v1"
)

// Isolate the union operation after lowering one-minute weekly UTC rules to
// minute-of-week slots. No date predicates, timezone changes or exclusions.
// All indexes own their data. Each traversal starts cold with a caller-owned
// output buffer. These bounds do not predict general calendar evaluation cost.
const weekSlots = 7 * 24 * 60

var unionSizes = []int{1, 4, 128, 1000, 10000}
var unionStrategies = []string{"scan", "heap", "mask", "sorted"}

func unionFixture(n int) []int {
	slots := make([]int, n)
	for i := range slots {
		// 3919 is coprime to 10080. Distribute distinct events over the week.
		slots[i] = (3919*i + 555) % weekSlots
	}
	return slots
}

type weekIndex struct {
	days    uint8
	hours   [7]uint32
	minutes [7][24]uint64
}

func (w *weekIndex) next(after int) int {
	start := after - after%weekSlots
	d, h, m := after%weekSlots/1440, after/60%24, after%60
	if rest := w.minutes[d][h] & (^uint64(0) << (m + 1)); rest != 0 {
		return start + d*1440 + h*60 + bits.TrailingZeros64(rest)
	}
	remaining := w.hours[d] & (^uint32(0) << (h + 1))
	if remaining == 0 {
		days := w.days & (^uint8(0) << (d + 1))
		if days == 0 {
			days = w.days
			start += weekSlots
		}
		d = bits.TrailingZeros8(days)
		remaining = w.hours[d]
	}
	h = bits.TrailingZeros32(remaining)
	return start + d*1440 + h*60 + bits.TrailingZeros64(w.minutes[d][h])
}

// A heap entry only needs its next timestamp. Every source has the same
// period, so updating a consumed entry requires a single downward sift.
func weekSift(heads []int, root int) {
	for child := root*2 + 1; child < len(heads); child = root*2 + 1 {
		if child+1 < len(heads) && heads[child+1] < heads[child] {
			child++
		}
		if heads[root] <= heads[child] {
			return
		}
		heads[root], heads[child] = heads[child], heads[root]
		root = child
	}
}

type weekPlan struct {
	strategy string
	slots    []int
	index    *weekIndex
}

func buildWeekPlan(strategy string, slots []int) weekPlan {
	p := weekPlan{strategy: strategy}
	switch strategy {
	case "mask":
		w := new(weekIndex)
		for _, s := range slots {
			d, h, m := s/1440, s/60%24, s%60
			w.days |= 1 << d
			w.hours[d] |= 1 << h
			w.minutes[d][h] |= 1 << m
		}
		p.index = w
	case "scan", "heap", "sorted":
		p.slots = slices.Clone(slots)
		if strategy == "sorted" {
			slices.Sort(p.slots)
		}
	default:
		panic("unknown strategy")
	}
	return p
}

func (p weekPlan) fill(after int, out []int) {
	switch p.strategy {
	case "scan":
		// A monotone cursor means we can scan relative to the current
		// week without allocating or storing one head per source.
		for i := range out {
			relative := after % weekSlots
			best := 2 * weekSlots
			for _, slot := range p.slots {
				if slot <= relative {
					slot += weekSlots
				}
				best = min(best, slot)
			}
			after += best - relative
			out[i] = after
		}
	case "heap":
		heads := make([]int, len(p.slots))
		start := after - after%weekSlots
		for i, slot := range p.slots {
			heads[i] = start + slot
			if heads[i] <= after {
				heads[i] += weekSlots
			}
		}
		for i := len(heads)/2 - 1; i >= 0; i-- {
			weekSift(heads, i)
		}
		for i := range out {
			out[i] = heads[0]
			if i+1 < len(out) {
				for heads[0] == out[i] {
					heads[0] += weekSlots
					weekSift(heads, 0)
				}
			}
		}
	case "mask":
		for i := range out {
			after = p.index.next(after)
			out[i] = after
		}
	case "sorted":
		start := after - after%weekSlots
		j, _ := slices.BinarySearch(p.slots, after-start+1)
		for i := range out {
			if j == len(p.slots) {
				j = 0
				start += weekSlots
			}
			slot := p.slots[j]
			out[i] = start + slot
			for j < len(p.slots) && p.slots[j] == slot {
				j++
			}
		}
	}
}

// Compare every result to the general Go evaluator, including duplicates,
// correlated fields, strict cursor boundaries and the Saturday/Sunday wrap.
func TestUnionExperiment(t *testing.T) {
	epoch := time.Date(2026, 1, 4, 0, 0, 0, 0, time.UTC) // Sunday
	for _, n := range append(slices.Clone(unionSizes), 0) {
		slots := unionFixture(n)
		if n == 0 {
			slots = []int{0, 0, 59, 60, 60, 1439, 1440, 1441, weekSlots - 1, weekSlots - 1}
		}
		spec := new(schedulepb.ScheduleSpec)
		for _, slot := range slots {
			spec.CronString = append(spec.CronString, fmt.Sprintf("%d %d * * %d", slot%60, slot/60%24, slot/1440))
		}
		cs, err := Compile(spec)
		if err != nil {
			t.Fatal(err)
		}
		for _, after := range []int{0, slots[0], weekSlots - 2, weekSlots*2 + 59} {
			it := cs.Iterator("", epoch.Add(time.Duration(after)*time.Minute))
			var want, got [100]int
			for i := range want {
				r, err := it.Next()
				if err != nil || r.Next.IsZero() {
					t.Fatalf("n=%d result %d: %v", n, i, err)
				}
				want[i] = int(r.Next.Sub(epoch) / time.Minute)
			}
			for _, strategy := range unionStrategies {
				p := buildWeekPlan(strategy, slots)
				for _, count := range []int{1, 100} {
					clear(got[:])
					p.fill(after, got[:count])
					if !slices.Equal(got[:count], want[:count]) {
						t.Fatalf("n=%d %s after=%d got %v want %v", n, strategy, after, got[:count], want[:count])
					}
				}
			}
		}
	}
}

func BenchmarkUnionExperiment(b *testing.B) {
	for _, n := range unionSizes {
		slots := unionFixture(n)
		for _, strategy := range unionStrategies {
			name := fmt.Sprintf("n%d/%s/", n, strategy)
			b.Run(name+"build", func(b *testing.B) {
				for b.Loop() {
					buildWeekPlan(strategy, slots)
				}
			})
			for _, query := range []struct {
				name  string
				count int
			}{{"one", 1}, {"batch100", 100}} {
				b.Run(name+query.name, func(b *testing.B) {
					p := buildWeekPlan(strategy, slots)
					out := make([]int, query.count)
					after := 0
					for b.Loop() {
						p.fill(after, out)
						after = (after + 3919) % weekSlots
					}
				})
			}
		}
	}
}
