package scheduler

import (
	schedulepb "go.temporal.io/api/schedule/v1"
	"testing"
	"time"
)

func TestMergeCorrelation(t *testing.T) {
	s, err := Compile(&schedulepb.ScheduleSpec{CronString: []string{"0 9 * * 1", "0 17 * * 1", "0 9 * * 2", "0 0 8 * * 1 2030"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.calendar) != 3 || len(s.CanonicalForm().StructuredCalendar) != 4 {
		t.Fatal("unexpected group count or canonical mutation")
	}
	it := s.Iterator("", time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC))
	for _, want := range []string{"05 09", "05 17", "06 09", "12 09"} {
		r, err := it.Next()
		if err != nil || r.Next.Format("02 15") != want {
			t.Fatalf("%v want %v", r, want)
		}
	}
}
