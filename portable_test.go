package scheduler

import (
	"testing"

	schedulepb "go.temporal.io/api/schedule/v1"
)

func TestPortableCanonicalZone(t *testing.T) {
	input := &schedulepb.ScheduleSpec{CronString: []string{
		"TZ=America/New_York @every 5s",
		"CRON_TZ=America/New_York 0 0 * * *",
	}}
	p, err := (CompileOptions{PortableZones: true}).Compile(input)
	if err != nil {
		t.Fatal(err)
	}
	view, _, err := p.CanonicalView()
	if err != nil {
		t.Fatal(err)
	}
	if view.TimezoneName != "America/New_York" || len(view.Interval) != 1 || input.TimezoneName != "" {
		t.Fatalf("incorrect projection %v or mutated input %v", view, input)
	}
}
