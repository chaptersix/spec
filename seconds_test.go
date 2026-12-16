package scheduler

import (
	"testing"
	"time"

	schedulepb "go.temporal.io/api/schedule/v1"
)

// Use real UTC seconds as the reference domain. No calls to production
// matchers, next-time arithmetic, local-to-UTC construction or timezone bounds.
func TestSecondEnumeration(t *testing.T) {
	for _, tc := range []struct{ zone, day string }{
		{"Europe/Berlin", "2026-10-25T00:00:00Z"},
		{"Australia/Lord_Howe", "2026-10-03T14:00:00Z"},
		{"Pacific/Apia", "2011-12-30T08:00:00Z"},
		{"America/New_York", "2026-03-08T05:00:00Z"},
	} {
		t.Run(tc.zone, func(t *testing.T) {
			start, err := time.Parse(time.RFC3339, tc.day)
			if err != nil {
				t.Fatal(err)
			}
			loc, err := time.LoadLocation(tc.zone)
			if err != nil {
				t.Fatal(err)
			}
			input := &schedulepb.ScheduleSpec{TimezoneName: tc.zone, CronString: []string{"13 15,30 * * * * *", "0 0 * * * * *", "@every 197s/13s"}, ExcludeCalendar: []*schedulepb.CalendarSpec{{Hour: "*", Minute: "30", Second: "*"}}}
			cs, err := Compile(input)
			if err != nil {
				t.Fatal(err)
			}
			it := cs.Iterator("", start)
			r, err := it.Next()
			if err != nil {
				t.Fatal(err)
			}
			end := start.Add(6 * time.Hour)
			for ts := start.Add(time.Second); !ts.After(end); ts = ts.Add(time.Second) {
				_, m, s := ts.In(loc).Clock()
				match := (s == 13 && (m == 15 || m == 30) || s == 0 && m == 0 || (ts.Unix()-13)%197 == 0) && m != 30
				if match != ts.Equal(r.Next) {
					t.Fatalf("at %v expected match %v, next %v", ts, match, r.Next)
				}
				if match {
					r, err = it.Next()
					if err != nil {
						t.Fatal(err)
					}
				}
			}
			if !r.Next.After(end) {
				t.Fatal("missing next occurrence")
			}
		})
	}
}
