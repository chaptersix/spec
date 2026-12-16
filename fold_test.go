package scheduler

import (
	"testing"
	"time"

	schedulepb "go.temporal.io/api/schedule/v1"
)

func TestCalendarFold(t *testing.T) {
	s := &schedulepb.ScheduleSpec{TimezoneName: "America/New_York", CronString: []string{"30 1 * * *"}}
	start := time.Date(2026, 11, 1, 5, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		mode            FoldPolicy
		before, between int
	}{
		{FoldBoth, 30, 90}, {FoldEarlier, 30, 1530}, {FoldLater, 90, 90}, {FoldSkip, 1530, 1530},
	} {
		p, err := CompileWithFold(s, c.mode)
		if err != nil {
			t.Fatal(err)
		}
		for cursor, want := range map[int]int{0: c.before, 45: c.between} {
			got, err := p.GetNextTime("", start.Add(time.Duration(cursor)*time.Minute))
			if err != nil || !got.Next.Equal(start.Add(time.Duration(want)*time.Minute)) {
				t.Fatalf("policy %v after +%d: %v %v", c.mode, cursor, got, err)
			}
		}
	}
	if _, err := CompileWithFold(s, 255); err == nil {
		t.Fatal("unknown policy")
	}
}
