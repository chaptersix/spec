package scheduler

import (
	"context"
	"testing"
	"time"

	schedulepb "go.temporal.io/api/schedule/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestSlicedSearch(t *testing.T) {
	for _, tc := range []struct {
		raw, at string
		options CompileOptions
	}{
		{`{"cronString":["0,3,5,8 0 0 1 1 * 2026","@every 5s"],"excludeCalendar":[{"second":"3"}],"jitter":"4s"}`, "2025-12-31T23:59:59.999Z", CompileOptions{}},
		{`{"cronString":["30 2 * * *"],"timezoneName":"America/New_York","jitter":"2s"}`, "2026-03-08T06:59:59Z", CompileOptions{Gap: GapShiftForward}},
		{`{"cronString":["30 1 * * *"],"timezoneName":"America/New_York"}`, "2026-11-01T04:00:00Z", CompileOptions{Fold: FoldLater}},
		{`{"cronString":["@every 1s"],"excludeCalendar":[{"second":"0-29","minute":"*","hour":"*","year":"2000-2099"},{"second":"30-59","minute":"*","hour":"*","year":"2000-2099"}]}`, "2026-01-01T00:00:00Z", CompileOptions{}},
		{`{"cronString":["0 0 0 1 1 * 2020"]}`, "2026-01-01T00:00:00Z", CompileOptions{}},
	} {
		d, err := tc.options.CompileJSON(tc.raw)
		if err != nil {
			t.Fatal(err)
		}
		after, err := time.Parse(time.RFC3339Nano, tc.at)
		if err != nil {
			t.Fatal(err)
		}
		want, err := d.plan.GetNextTime("653", after)
		if err != nil {
			t.Fatal(err)
		}
		s := d.Search("653", after)
		defer s.Close()
		for i := 0; ; i++ {
			if i > 10000 {
				t.Fatal("no progress", tc.raw)
			}
			got, done, err := s.Step(context.Background(), 1)
			if done {
				if i == 0 || got != want || err != nil {
					t.Fatal(tc.raw, i, got, want, err)
				}
				again, complete, e := s.Resume(context.Background())
				if !complete || again != want || e != nil {
					t.Fatal(again, e)
				}
				break
			}
			if got != (GetNextTimeResult{}) || err != nil {
				t.Fatal(got, err)
			}
		}
	}
}

func TestSearchRetainsProgress(t *testing.T) {
	limit := 10
	plan, err := NewSpecBuilder(func() int { return 3 }, func() int { return limit }).NewCompiledSpec(&schedulepb.ScheduleSpec{CronString: []string{"@every 1s"}, ExcludeCalendar: []*schedulepb.CalendarSpec{{Second: "1-50", Minute: "*", Hour: "*"}}})
	if err != nil {
		t.Fatal(err)
	}
	s := plan.Search("", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	defer s.Close()
	probes := 0
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	plan.excludes[0].year = func(int) bool {
		probes++
		if probes == 5 {
			cancel()
		}
		return true
	}
	if r, done, e := s.Resume(ctx); done || e != context.Canceled || !r.Next.IsZero() || probes != 5 {
		t.Fatal(r, done, e, probes)
	}
	limit = 0
	if r, done, e := s.Resume(context.Background()); !done || e != ErrComputeLimitExceeded || !r.ComputeLimitWarning || probes != 10 {
		t.Fatal(r, done, e, probes)
	}
}

func TestSearchClose(t *testing.T) {
	d, err := CompileJSON(`{"cronString":["@daily"]}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, budget := range []int{0, 1, 2} {
		s := d.Search("", time.Now())
		if _, done, e := s.Step(context.Background(), budget); done || e != nil {
			t.Fatal(done, e)
		}
		s.Close()
		s.Close()
		if _, done, e := s.Resume(context.Background()); !done || e != ErrSearchClosed {
			t.Fatal(done, e)
		}
	}
}

// Compare against an unoptimized walk around both the warning and hard cap.
func TestSplitExclusionBoundaries(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, end := range []int{2, 3, 4, 5, 6} {
		for _, limit := range []int{0, 5} {
			p, err := NewSpecBuilder(func() int { return 3 }, func() int { return limit }).NewCompiledSpec(&schedulepb.ScheduleSpec{
				CronString:      []string{"@every 1s"},
				EndTime:         timestamppb.New(start.Add(time.Duration(end)*time.Second + 500*time.Millisecond)),
				ExcludeCalendar: []*schedulepb.CalendarSpec{{Second: "0-30", Minute: "*", Hour: "*", Year: "2026"}, {Second: "30-59", Minute: "*", Hour: "*", Year: "2026"}},
			})
			if err != nil {
				t.Fatal(err)
			}
			slow := *p
			slow.fullDays = nil
			slow.denseUTC = false
			want, e := slow.GetNextTime("", start)
			s := p.Search("", start)
			defer s.Close()
			for i := 0; ; i++ {
				if i > 25 {
					t.Fatal("unbounded work")
				}
				got, done, err := s.Step(context.Background(), 1)
				if done {
					if got != want || err != e {
						t.Fatalf("end=%d limit=%d: %v %v want %v %v", end, limit, got, err, want, e)
					}
					break
				}
			}
		}
	}
}

func TestSearchCalendarProgress(t *testing.T) {
	d, err := CompileJSON(`{"cronString":["0 0 0 1 1 * 2100"]}`)
	if err != nil {
		t.Fatal(err)
	}
	c := d.plan.calendar[0]
	year := c.year
	probes := 0
	c.year = func(y int) bool { probes++; return year(y) }
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	want, err := d.plan.GetNextTime("", start)
	if err != nil {
		t.Fatal(err)
	}
	expected := probes
	probes = 0
	s := d.Search("", start)
	defer s.Close()
	for i := 0; i < 500; i++ {
		if got, done, e := s.Step(context.Background(), 1); done {
			if e != nil || got != want || probes != expected || i < 2 {
				t.Fatal(got, e, probes, expected, i)
			}
			return
		}
	}
	t.Fatal("calendar restarted")
}
