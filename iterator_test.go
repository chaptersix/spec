package scheduler

import (
	"fmt"
	schedulepb "go.temporal.io/api/schedule/v1"
	"google.golang.org/protobuf/types/known/durationpb"
	"testing"
	"time"
)

func TestIterator(t *testing.T) {
	for _, zone := range []string{"UTC", "Europe/Berlin", "Australia/Lord_Howe"} {
		for _, start := range []string{"2026-10-24T23:00:00Z", "2026-10-03T15:00:00Z"} {
			for _, jitter := range []time.Duration{0, 1500 * time.Millisecond, 20 * time.Minute} {
				cs, err := Compile(&schedulepb.ScheduleSpec{TimezoneName: zone, CronString: []string{"*/5 * * * *", "15,30 2 * * *", "0 0 0 1 1 * 2100", "@every 90s", "@every 5m"}, ExcludeCalendar: []*schedulepb.CalendarSpec{{Minute: "30", Hour: "*"}}, Jitter: durationpb.New(jitter)})
				if err != nil {
					t.Fatal(err)
				}
				a, _ := time.Parse(time.RFC3339, start)
				it := cs.Iterator("seed", a)
				for range 200 {
					r, e := it.Next()
					w, we := cs.GetNextTime("seed", a)
					if e != we || r != w || !r.Next.After(a) {
						t.Fatalf("%s after %v got %+v %v want %+v %v", zone, a, r, e, w, we)
					}
					a = r.Next
				}
			}
		}
	}
}

func BenchmarkTraversal(b *testing.B) {
	for _, n := range []int{2, 32, 128} {
		s := &schedulepb.ScheduleSpec{TimezoneName: "America/New_York", Jitter: durationpb.New(time.Minute)}
		for i := range n {
			s.CronString = append(s.CronString, fmt.Sprintf("%d %d * * *", i%60, i%23))
		}
		cs, err := Compile(s)
		if err != nil {
			b.Fatal(err)
		}
		start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		for _, mode := range []string{"stateless", "iterator"} {
			b.Run(fmt.Sprintf("%d/%s", n, mode), func(b *testing.B) {
				for b.Loop() {
					a := start
					if mode == "iterator" {
						it := cs.Iterator("seed", a)
						for range 100 {
							_, _ = it.Next()
						}
					} else {
						for range 100 {
							r, _ := cs.GetNextTime("seed", a)
							a = r.Next
						}
					}
				}
			})
		}
	}
}
