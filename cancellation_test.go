package scheduler

import (
	"context"
	"testing"
	"time"

	schedulepb "go.temporal.io/api/schedule/v1"
	"google.golang.org/protobuf/types/known/durationpb"
)

func TestCanceledLookup(t *testing.T) {
	p, err := Compile(&schedulepb.ScheduleSpec{CronString: []string{"@daily"}})
	if err != nil {
		t.Fatal(err)
	}
	after := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	expired, cancel := context.WithDeadline(context.Background(), after.AddDate(-100, 0, 0))
	defer cancel()
	if r, err := p.GetNextTimeContext(expired, "", after); err != context.DeadlineExceeded || !r.Next.IsZero() {
		t.Fatalf("expired lookup: %v %v", r, err)
	}

	// Trigger cancellation inside a single calendar, before raw() finds
	// any candidate. The search must unwind without scanning the horizon.
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	probes := 0
	p.calendar[0].year = func(int) bool {
		probes++
		if probes == 2 {
			stop()
		}
		return false
	}
	r, err := p.GetNextTimeContext(ctx, "", after)
	if err != context.Canceled || !r.Next.IsZero() || probes > 3 {
		t.Fatalf("canceled search: %v %v after %d probes", r, err, probes)
	}
}

func TestCanceledIteratorRetry(t *testing.T) {
	p, err := Compile(&schedulepb.ScheduleSpec{
		CronString:      []string{"@every 1s", "@every 3s"},
		ExcludeCalendar: []*schedulepb.CalendarSpec{{Second: "1-50", Minute: "*", Hour: "*"}},
		Jitter:          durationpb.New(time.Second),
	})
	if err != nil {
		t.Fatal(err)
	}
	after := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	want, err := p.GetNextTime("seed", after)
	if err != nil {
		t.Fatal(err)
	}
	it := p.Iterator("seed", after)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	checks := 0
	p.excludes[0].year = func(int) bool {
		checks++
		if checks == 10 {
			cancel()
		}
		return true
	}
	if got, err := it.NextContext(ctx); err != context.Canceled || !got.Next.IsZero() || checks != 10 {
		t.Fatalf("got %v %v after %d checks", got, err, checks)
	}
	if got, err := it.NextContext(context.Background()); err != nil || got != want {
		t.Fatalf("retry: got %v %v, want %v", got, err, want)
	}
}
