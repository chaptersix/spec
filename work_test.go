//go:build workcounts

package scheduler_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	scheduler "github.com/chaptersix/spec"
	"github.com/chaptersix/spec/internal/work"
	"github.com/chaptersix/spec/recurrence"
)

type searchWork struct {
	Months, Days, Transitions, Cycles, Rejected int64
}

func takeWork() searchWork {
	return searchWork{work.Months.Take(), work.Days.Take(), work.Transitions.Take(), work.Cycles.Take(), work.Rejected.Take()}
}

func TestSearchWork(t *testing.T) {
	data, err := os.ReadFile("rust/tests/data/work.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name, Source string
		After, Want  time.Time
		searchWork
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			var next func() time.Time
			if strings.HasPrefix(tc.Source, "{") {
				p, err := scheduler.CompileJSON(tc.Source)
				if err != nil {
					t.Fatal(err)
				}
				next = func() time.Time {
					result, err := p.Iterator("", tc.After).Next()
					if err != nil {
						t.Fatal(err)
					}
					return result.Next
				}
			} else {
				p, err := recurrence.Compile(tc.Source)
				if err != nil {
					t.Fatal(err)
				}
				next = func() time.Time {
					result, ok := p.Next(tc.After)
					if !ok {
						t.Fatal("unexpected exhaustion")
					}
					return result
				}
			}
			takeWork()
			for run := 0; run < 2; run++ {
				if got := next(); !got.Equal(tc.Want) {
					t.Fatalf("got %v, want %v", got, tc.Want)
				}
				got := takeWork()
				t.Logf("lookup %d: %+v", run+1, got)
				limit := tc.searchWork
				if run == 1 {
					limit.Months = 1
					limit.Days = 1
					limit.Transitions = 4
					limit.Cycles = 0
				}
				if got.Months > limit.Months || got.Days > limit.Days ||
					got.Transitions > limit.Transitions || got.Cycles != limit.Cycles || got.Rejected != limit.Rejected {
					t.Fatalf("outside work budget %+v", limit)
				}
			}
		})
	}
}

func TestSearchWorkCachedBlackouts(t *testing.T) {
	data, err := os.ReadFile("rust/tests/data/work.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name, Source string
		After, Want  time.Time
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		if tc.Name != "dense" && tc.Name != "excluded-years" && tc.Name != "split-years" {
			continue
		}
		t.Run(tc.Name, func(t *testing.T) {
			d, err := scheduler.CompileJSON(tc.Source)
			if err != nil {
				t.Fatal(err)
			}
			cache := d.NewSeekCache(1)
			takeWork()
			check := func(after time.Time, warning bool, inspected int64) {
				t.Helper()
				r, err := cache.Seek(after, "")
				w := takeWork()
				if err != nil || !r.Nominal.Equal(tc.Want) || r.ComputeLimitWarning != warning || w.Rejected != inspected {
					t.Fatalf("after %v: %v %v work %+v", after, r, err, w)
				}
			}
			check(tc.After, true, 1)
			for _, seconds := range []int{86400, 86401, 1} {
				check(tc.Want.Add(-time.Duration(seconds)*time.Second+999*time.Millisecond), seconds > 86400, 0)
			}
			check(tc.After, true, 0)
		})
	}
}
