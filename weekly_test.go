package scheduler

import (
	"testing"
	"time"
)

func TestWeeklyUTCPhases(t *testing.T) {
	d, err := CompileJSON(`{"cronString":["0 0 0 * * 4 *"]}`)
	if err != nil || d.plan.weeklyUTC != 1 {
		t.Fatalf("Thursday midnight: %v %+v", err, d)
	}
	c := d.plan.calendar[0]
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range 7 * 86400 {
		want := start.Add(time.Duration(i) * time.Second)
		c.dayOfWeek = 1 << want.Weekday()
		c.hour = 1 << want.Hour()
		c.minute = 1 << want.Minute()
		c.second = 1 << want.Second()
		d.plan.weeklyUTC = c.weeklyPhase()
		if d.plan.weeklyUTC == 0 || d.plan.rawNextTime(start.Add(-time.Nanosecond)) != want || d.plan.rawNextTime(want) != want.AddDate(0, 0, 7) {
			t.Fatal(want)
		}
	}
}
func TestWeeklyUTCSelection(t *testing.T) {
	for _, source := range []string{
		`{"cronString":["0 0 * * MON,FRI"]}`,
		`{"cronString":["0 0 1 * MON"]}`,
		`{"cronString":["0 0 * FEB MON"]}`,
		`{"cronString":["0 0 0 * * 1 2026"]}`,
		`{"cronString":["0 0 * * MON"],"timezoneName":"America/New_York"}`,
		`{"cronString":["0 0 * * MON","@every 1h"]}`,
	} {
		d, err := CompileJSON(source)
		if err != nil || d.plan.weeklyUTC != 0 {
			t.Fatalf("%s: %v", source, err)
		}
	}
	d, err := CompileJSON(`{"cronString":["0 0 * * MON"],"excludeCalendar":[{"dayOfMonth":"1"}],"jitter":"800000s"}`)
	if err != nil || d.plan.weeklyUTC == 0 {
		t.Fatal(err)
	}
	general := *d.plan
	general.weeklyUTC = 0
	for _, year := range []int{1969, 2026, 2100, 2101} {
		after := time.Date(year, 12, 17, 0, 0, 0, 1, time.UTC)
		for range 5 {
			got, err := d.plan.GetNextTime("owner", after)
			want, e := general.GetNextTime("owner", after)
			if err != nil || e != nil || got != want {
				t.Fatalf("%v: %v %v vs %v %v", after, got, err, want, e)
			}
			if got.Next.IsZero() {
				break
			}
			after = got.Next
		}
	}
}
