package scheduler

import (
	"errors"
	"fmt"
	legacy "github.com/chaptersix/spec/internal/legacy"
	schedulepb "go.temporal.io/api/schedule/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
	"testing"
	"time"
)

// Keep this corpus away from intentional behavior changes (DST gaps/folds
// fractional lower bounds and timestamps before the first interval phase). Test those independently.
func FuzzLegacy(f *testing.F) {
	for i := range 32 {
		f.Add(uint32(i*73913), int64(i*3331))
	}
	f.Fuzz(func(t *testing.T, x uint32, offset int64) {
		after := time.Unix(1700000000+offset%100000000, int64(x%1e9)).UTC()
		cron := fmt.Sprintf("%d * * * *", x%60)
		input := &schedulepb.ScheduleSpec{
			CronString:      []string{cron, cron, fmt.Sprintf("*/%d * * * * * *", 1+x%55)},
			Interval:        []*schedulepb.IntervalSpec{{Interval: durationpb.New(time.Duration(1+x%120) * time.Second)}},
			ExcludeCalendar: []*schedulepb.CalendarSpec{{Second: fmt.Sprint(x % 10), Minute: "*", Hour: "*"}},
			TimezoneName:    []string{"UTC", "Asia/Kathmandu", "America/Phoenix"}[x%3],
			StartTime:       timestamppb.New(after.Truncate(time.Second).Add(time.Second)), EndTime: timestamppb.New(after.Add(8 * time.Minute)),
			Jitter: durationpb.New(time.Duration(x%10000) * time.Millisecond)}
		if x%17 == 1 {
			input.CronString[0] = "bad"
		}
		warn := func() int { return 1 }
		limit := func() int { return 40 }
		a, e := NewSpecBuilder(warn, limit).NewCompiledSpec(input)
		b, w := legacy.NewSpecBuilder(warn, limit).NewCompiledSpec(input)
		if (e == nil) != (w == nil) || (e != nil && fmt.Sprint(errors.Unwrap(e)) != fmt.Sprint(w)) {
			t.Fatalf("errors %v / %v", e, w)
		}
		if e != nil {
			return
		}
		if !proto.Equal(a.CanonicalForm(), b.CanonicalForm()) || a.DuplicatesRemoved() != b.DuplicatesRemoved() {
			t.Fatal("canonical mismatch")
		}
		for range 30 {
			got, err := a.GetNextTime("namespace-id", after)
			want, refErr := b.GetNextTime("namespace-id", after)
			if got != GetNextTimeResult(want) || fmt.Sprint(err) != fmt.Sprint(refErr) {
				t.Fatalf("after %v got %+v %v want %+v %v", after, got, err, want, refErr)
			}
			if err != nil || got.Next.IsZero() {
				break
			}
			after = got.Next
		}
	})
}
