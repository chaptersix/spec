package recurrence

import (
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"
)

// Build independent cutoffs from the uncounted stream. Concurrent seeks
// exercise lazy initialization from different positions on the same plan.
func TestCountCutoff(t *testing.T) {
	for _, rule := range []string{
		"DAILY", "DAILY;INTERVAL=3", "WEEKLY", "WEEKLY;BYDAY=MO,FR,SU", "WEEKLY;INTERVAL=3;BYDAY=SU,MO,TU;WKST=WE", "WEEKLY;BYDAY=MO,SU;WKST=SU;INTERVAL=2",
		"MONTHLY;BYDAY=2SU,3SU", "MONTHLY;BYDAY=SU;BYSETPOS=2", "MONTHLY;BYDAY=SU;BYSETPOS=-3", "YEARLY;BYMONTH=3;BYDAY=SU",
	} {
		t.Run(rule, func(t *testing.T) {
			source := "DTSTART;TZID=America/New_York:20260315T023000\nRRULE:FREQ=" + rule
			plain, err := Compile(source)
			if err != nil {
				t.Fatal(err)
			}
			seq, err := plain.Preview(time.Time{}, 100)
			if err != nil || len(seq) != 100 {
				t.Fatal(len(seq), err)
			}
			for _, n := range []int{1, 2, 50, 97} {
				p, err := Compile(fmt.Sprintf("%s;COUNT=%d", source, n))
				if err != nil {
					t.Fatal(err)
				}
				var wg sync.WaitGroup
				for _, i := range []int{0, n / 2, n - 1, n, n + 1} {
					wg.Go(func() {
						got, err := p.Preview(seq[i].Add(-time.Nanosecond), 100)
						if err != nil || !slices.Equal(got, seq[min(n, i):n]) {
							t.Errorf("n=%d i=%d got %v %v", n, i, got, err)
						}
					})
				}
				wg.Wait()
			}
		})
	}
}

func TestGridSeek(t *testing.T) {
	for _, tc := range []struct{ source, after, want string }{
		{"DTSTART:20000101T000000Z\nRRULE:FREQ=SECONDLY", "2100-12-31T23:59:58Z", "2100-12-31T23:59:59Z"},
		{"DTSTART;TZID=America/New_York:20261101T000000\nRRULE:FREQ=SECONDLY;COUNT=7201", "2026-11-01T06:01:00Z", "2026-11-01T07:00:00Z"},
		{"DTSTART;TZID=Pacific/Apia:20111229T235959\nRRULE:FREQ=SECONDLY;COUNT=2", "2011-12-30T09:59:59Z", "2011-12-30T10:00:00Z"},
	} {
		p, err := Compile(tc.source)
		if err != nil {
			t.Fatal(err)
		}
		after, _ := time.Parse(time.RFC3339, tc.after)
		rows, err := p.Preview(after, 2)
		if err != nil || len(rows) != 1 || rows[0].Format(time.RFC3339) != tc.want {
			t.Errorf("%s got %v %v", tc.source, rows, err)
		}
	}
}

func TestPartialWeekAtHorizon(t *testing.T) {
	p, err := Compile("DTSTART:21001227T090000Z\nRRULE:FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR,SA,SU;COUNT=8")
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.Preview(time.Time{}, 10)
	if err != nil || len(got) != 5 || got[4].Day() != 31 {
		t.Fatalf("partial week got %v %v", got, err)
	}
}
