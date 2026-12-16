package scheduler

import (
	schedulepb "go.temporal.io/api/schedule/v1"
	"strconv"
	"sync"
	"testing"
	"time"
)

func TestBuilderNamedZones(t *testing.T) {
	b := NewSpecBuilder(func() int { return 0 }, func() int { return 0 })
	const name = "America/New_York"
	now := time.Now()
	first, err := b.zones.load(name, now)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			cs, err := b.NewCompiledSpec(&schedulepb.ScheduleSpec{CronString: []string{"@daily"}, TimezoneName: name})
			if err != nil || cs.tz != first {
				t.Errorf("zone not reused: %v", err)
			}
		})
	}
	wg.Wait()
	if _, err := b.NewCompiledSpec(&schedulepb.ScheduleSpec{CronString: []string{"@daily"}, TimezoneName: name, TimezoneData: []byte("invalid")}); err == nil {
		t.Fatal("named cache masked bad custom zone")
	}
	newer, err := b.zones.load(name, now.Add(24*time.Hour))
	if err != nil || newer == first {
		t.Fatal("failed to refresh expired entry", err)
	}
	for i := range zoneCapacity + 1 {
		if _, err := b.zones.load("../"+strconv.Itoa(i), now); err == nil {
			t.Fatal("unexpected zone")
		}
	}
	if len(b.zones.entries) > zoneCapacity {
		t.Fatal("unbounded cache")
	}
}
