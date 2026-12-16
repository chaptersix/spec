package recurrence

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestClockCombinations(t *testing.T) {
	for _, tc := range []struct{ anchor, rule, want string }{
		{":20260101T091530Z", "DAILY;BYMONTH=1,12;BYMONTHDAY=1,-1;BYDAY=TH,FR;BYHOUR=8,9;BYMINUTE=15,45;COUNT=3", "20260101T091530Z 20260101T094530Z 20261231T081530Z"},
		{":20260101T091530Z", "WEEKLY;BYDAY=TH,FR;BYHOUR=8,9;BYSECOND=0,30;COUNT=3", "20260101T091530Z 20260102T081500Z 20260102T081530Z"},
		{":20260101T091530Z", "MONTHLY;BYHOUR=8,9,17;BYSETPOS=-2;COUNT=2", "20260101T091530Z 20260201T091530Z"},
		{":20260101T091530Z", "YEARLY;BYDAY=1TH;BYHOUR=8,9;COUNT=3", "20260101T091530Z 20270107T081530Z 20270107T091530Z"},
		{";TZID=America/New_York:20260208T033000", "MONTHLY;BYDAY=SU;BYHOUR=2,3;BYSETPOS=4;COUNT=3", "20260208T083000Z 20260315T063000Z 20260412T073000Z"},
		{";TZID=America/New_York:20260308T015958", "MINUTELY;BYSECOND=0,58;COUNT=3", "20260308T065958Z 20260308T070000Z 20260308T070058Z"},
		{";TZID=America/New_York:20261101T013000", "HOURLY;BYMINUTE=0,30;COUNT=3", "20261101T053000Z 20261101T070000Z 20261101T073000Z"},
		{":20260101T000000Z", "SECONDLY;BYSECOND=0,14;INTERVAL=7;COUNT=3\nEXDATE:20260101T000014Z\nRDATE:20260101T000055Z", "20260101T000000Z 20260101T000055Z 20260101T000700Z"},
	} {
		t.Run(tc.rule, func(t *testing.T) {
			p, err := Compile("DTSTART" + tc.anchor + "\nRRULE:FREQ=" + tc.rule)
			if err != nil {
				t.Fatal(err)
			}
			var want []time.Time
			for _, s := range strings.Fields(tc.want) {
				v, err := time.Parse("20060102T150405Z", s)
				if err != nil {
					t.Fatal(err)
				}
				want = append(want, v)
			}
			var after time.Time
			for i := 0; i <= len(want); i++ {
				got, err := p.Preview(after, 10)
				if err != nil || !slices.Equal(got, want[i:]) {
					t.Fatalf("after %v got %v %v expected %v", after, got, err, want[i:])
				}
				if n := testing.AllocsPerRun(10, func() { p.Next(after) }); n != 0 {
					t.Fatalf("allocated %v", n)
				}
				next, ok := p.Next(after)
				if ok != (i < len(want)) || ok && next != want[i] {
					t.Fatal(next, ok)
				}
				after = next
			}
		})
	}
}

func TestClockValidation(t *testing.T) {
	for _, part := range []string{"BYHOUR=24", "BYHOUR=9,09", "BYHOUR=12", "BYSECOND=60", "BYMINUTE=00,", "BYMINUTE=-1", "BYSECOND=+0", "BYSECOND=000", "BYDAY=1TH", "BYDAY=FR", "BYMONTHDAY=-1"} {
		if _, err := Compile("DTSTART:20260101T090000Z\nRRULE:FREQ=DAILY;" + part); err == nil {
			t.Fatalf("accepted %s", part)
		}
	}
}

// Compare integer phase selection to direct grid enumeration. Exercise
// rollovers with a cursor inside the minute and coprime intervals.
func TestClockPhase(t *testing.T) {
	for _, interval := range []int{1, 5, 7, 37, 61, 127, 9999} {
		p, err := Compile(fmt.Sprintf("DTSTART:20260101T235645Z\nRRULE:FREQ=SECONDLY;INTERVAL=%d;BYSECOND=0,15,45,59;COUNT=50", interval))
		if err != nil {
			t.Fatal(err)
		}
		var want []time.Time
		for v := p.start; len(want) < 50; v = v.Add(time.Duration(interval) * time.Second) {
			switch v.Second() {
			case 0, 15, 45, 59:
				want = append(want, v)
			}
		}
		got, err := p.Preview(p.start.Add(-time.Second), 100)
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("interval %d: %v %v", interval, got, err)
		}
	}
}

func TestClockCycleSkip(t *testing.T) {
	for _, rule := range []string{
		"SECONDLY;INTERVAL=61;BYSECOND=0",
		"SECONDLY;INTERVAL=37;BYHOUR=0,2;BYMINUTE=0,37;BYSECOND=0,1",
		"MINUTELY;INTERVAL=7;BYMINUTE=0,30;BYSECOND=0,17",
		"MINUTELY;INTERVAL=59;BYMINUTE=0",
		"HOURLY;INTERVAL=5;BYHOUR=0,2,4,13;BYMINUTE=0,5",
	} {
		const dt = "DTSTART;TZID=America/New_York:20260301T000000\nRRULE:FREQ="
		plain, err := Compile(dt + rule)
		if err != nil {
			t.Fatal(err)
		}
		// Walk forward in short uncounted pages across the spring gap.
		var cursor time.Time
		const n = 2000
		for range n / 100 {
			rows, e := plain.Preview(cursor, 100)
			if e != nil || len(rows) != 100 {
				t.Fatal(rule, len(rows), e)
			}
			cursor = rows[99]
		}
		p, err := Compile(dt + rule + fmt.Sprintf(";COUNT=%d", n))
		if err != nil {
			t.Fatal(err)
		}
		rows, e := p.Preview(cursor.Add(-time.Second), 2)
		if e != nil || len(rows) != 1 || !rows[0].Equal(cursor) {
			t.Fatalf("%s: expected only %v got %v %v", rule, cursor, rows, e)
		}
	}
}
