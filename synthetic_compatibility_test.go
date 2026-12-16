package scheduler

import (
	"fmt"
	"testing"
	"time"

	legacy "github.com/chaptersix/spec/internal/legacy"
	schedulepb "go.temporal.io/api/schedule/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func TestSyntheticScheduleCompatibility(t *testing.T) {
	cases := []struct {
		name string
		spec string
	}{
		{"interval", `{"interval":[{"interval":"60s"}]}`},
		{"phase", `{"interval":[{"interval":"45s","phase":"17s"}]}`},
		{"multiple intervals", `{"interval":[{"interval":"60s"},{"interval":"90s"}]}`},
		{"jitter", `{"interval":[{"interval":"60s"}],"jitter":"40s"}`},
		{"daily", `{"cronString":["0 9 * * *"]}`},
		{"weekday timezone", `{"cronString":["30 9 * * 1-5"],"timezoneName":"America/New_York"}`},
		{"daily timezone", `{"cronString":["15 8 * * *"],"timezoneName":"Asia/Kathmandu"}`},
		{"cron timezone", `{"cronString":["CRON_TZ=Europe/Berlin 30 4 * * *"]}`},
		{"multiple cron rules", `{"cronString":["0 9 * * 1","30 9 * * 1"]}`},
		{"overlapping sources", `{"cronString":["* * * * *"],"interval":[{"interval":"60s"}]}`},
		{"cron alias", `{"cronString":["@daily"]}`},
		{"cron comment", `{"cronString":["@daily # example"]}`},
		{"last weekday field", `{"cronString":["0 0 * * 5"]}`},
		{"calendar", `{"calendar":[{"hour":"10","minute":"15","dayOfWeek":"Mon-Fri"}]}`},
		{"structured calendar", `{"structuredCalendar":[{"second":[{"start":0}],"hour":[{"start":10}],"minute":[{"start":15}],"dayOfMonth":[{"start":1,"end":31}],"month":[{"start":1,"end":12}],"dayOfWeek":[{"start":1,"end":5}]}]}`},
		{"exclusion", `{"interval":[{"interval":"60s"}],"excludeCalendar":[{"minute":"0-20","hour":"*"}]}`},
		{"bounded", `{"interval":[{"interval":"60s"}],"startTime":"2026-01-01T00:02:00Z","endTime":"2026-01-01T00:05:00Z"}`},
		{"expired", `{"interval":[{"interval":"60s"}],"endTime":"2025-12-31T23:59:00Z"}`},
		{"leap day", `{"cronString":["0 12 29 2 *"]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var spec schedulepb.ScheduleSpec
			if err := protojson.Unmarshal([]byte(tc.spec), &spec); err != nil {
				t.Fatal(err)
			}
			warn := func() int { return 100 }
			limit := func() int { return 1000 }
			actual, err := NewSpecBuilder(warn, limit).NewCompiledSpec(&spec)
			if err != nil {
				t.Fatal(err)
			}
			frozen, err := legacy.NewSpecBuilder(warn, limit).NewCompiledSpec(&spec)
			if err != nil {
				t.Fatal(err)
			}
			if !proto.Equal(actual.CanonicalForm(), frozen.CanonicalForm()) {
				t.Fatal("canonical form changed")
			}
			cursor := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
			it := actual.Iterator("example", cursor)
			for range 100 {
				got, gotErr := it.Next()
				want, wantErr := frozen.GetNextTime("example", cursor)
				if got != GetNextTimeResult(want) || fmt.Sprint(gotErr) != fmt.Sprint(wantErr) {
					t.Fatalf("%v: got %v %v want %v %v", cursor, got, gotErr, want, wantErr)
				}
				if gotErr != nil || got.Next.IsZero() {
					break
				}
				cursor = got.Next
			}
		})
	}
}
