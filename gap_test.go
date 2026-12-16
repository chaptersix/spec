package scheduler

import (
	schedulepb "go.temporal.io/api/schedule/v1"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
	"testing"
	"time"
)

func TestGapWindow(t *testing.T) {
	start := time.Date(2026, 3, 8, 6, 0, 0, 0, time.UTC)
	spec := &schedulepb.ScheduleSpec{TimezoneName: "America/New_York", CronString: []string{"15,45 2 * * *", "15 3 * * *", "45 1 * * *"}, EndTime: timestamppb.New(start.Add(2 * time.Hour))}
	for mode, minutes := range map[GapPolicy][]int{GapSkip: {45, 75}, GapShiftForward: {45, 75, 105}, GapShiftBackward: {15, 45, 75}, GapNextValid: {45, 60, 75}} {
		p, err := CompileWithDST(spec, FoldEarlier, mode)
		if err != nil {
			t.Fatal(err)
		}
		after := start
		it := p.Iterator("", start)
		for _, m := range minutes {
			want := start.Add(time.Duration(m) * time.Minute)
			got, err := it.Next()
			one, e := p.GetNextTime("", after)
			if err != nil || e != nil || !got.Next.Equal(want) || !one.Next.Equal(want) {
				t.Fatalf("%v want %v got %v %v %v %v", mode, want, got, one, err, e)
			}
			after = want.Add(time.Millisecond)
		}
		if r, err := it.Next(); err != nil || !r.Next.IsZero() {
			t.Fatalf("end %v %v", r, err)
		}
	}
	if _, err := CompileWithDST(spec, FoldBoth, 255); err == nil {
		t.Fatal("unknown gap")
	}
}

func TestGapResolvedBeforeExclusionAndJitter(t *testing.T) {
	start := time.Date(2026, 3, 8, 7, 0, 0, 0, time.UTC)
	cal := &schedulepb.CalendarSpec{Hour: "2", Minute: "30"}
	spec := &schedulepb.ScheduleSpec{TimezoneName: "America/New_York", Calendar: []*schedulepb.CalendarSpec{cal}, ExcludeCalendar: []*schedulepb.CalendarSpec{cal}, StartTime: timestamppb.New(start)}
	for _, jitter := range []time.Duration{0, 48 * time.Hour} {
		spec.Jitter = durationpb.New(jitter)
		p, err := CompileWithDST(spec, FoldBoth, GapShiftForward)
		if err != nil {
			t.Fatal(err)
		}
		r, err := p.GetNextTime("seed", start.Add(-time.Hour))
		if err != nil || !r.Nominal.Equal(start.Add(30*time.Minute)) || !r.Next.Before(start.Add(23*time.Hour+30*time.Minute)) {
			t.Fatalf("%v %v", r, err)
		}
	}
}
