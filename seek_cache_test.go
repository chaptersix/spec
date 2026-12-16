package scheduler

import (
	"context"
	"testing"
	"time"

	schedulepb "go.temporal.io/api/schedule/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestSeekCacheMatchesIndependentLookups(t *testing.T) {
	for _, tc := range []struct {
		name, source, at string
		options          CompileOptions
	}{
		{"jitter", `{"cronString":["0,3,5,8 0 0 1 1 * 2026"],"excludeCalendar":[{"second":"3"}],"jitter":"4s"}`, "2026-01-01T00:00:00Z", CompileOptions{}},
		{"portable", `{"cronString":["TZ=America/New_York @every 5s"],"excludeCalendar":[{"second":"5"}]}`, "2026-01-01T05:00:00Z", CompileOptions{PortableZones: true}},
		{"gap", `{"timezoneName":"America/New_York","cronString":["30 2 * * *"],"jitter":"15s"}`, "2026-03-08T07:30:00Z", CompileOptions{Gap: GapShiftForward}},
		{"fold", `{"timezoneName":"America/New_York","cronString":["30 1 * * *"],"interval":[{"interval":"3600s","phase":"1800s"}]}`, "2026-11-01T05:30:00Z", CompileOptions{Fold: FoldLater}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, err := tc.options.CompileJSON(tc.source)
			if err != nil {
				t.Fatal(err)
			}
			at, err := time.Parse(time.RFC3339, tc.at)
			if err != nil {
				t.Fatal(err)
			}
			for _, size := range []int{0, 1, 4} {
				cache := d.NewSeekCache(size)
				for _, ms := range []int{-1, 0, 1, 2999, 4999, 5000, 8000, 9000, 3600000, 0, -1} {
					after := at.Add(time.Duration(ms) * time.Millisecond)
					for _, seed := range []string{"653", "two", "", "another owner with a longer seed"} {
						want, err := d.plan.GetNextTime(seed, after)
						if err != nil {
							t.Fatal(err)
						}
						got, err := cache.Seek(after, seed)
						if err != nil || got != want {
							t.Fatalf("size %d after %v seed %q: %v %v, want %v", size, after, seed, got, err, want)
						}
					}
				}
			}
		})
	}
}

func TestSeekCacheLimitChangesAndExhaustion(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	warn, limit := 3, 0
	builder := NewSpecBuilder(func() int { return warn }, func() int { return limit })
	for _, terminal := range []bool{false, true} {
		spec := &schedulepb.ScheduleSpec{CronString: []string{"@every 2s"}, ExcludeCalendar: []*schedulepb.CalendarSpec{{Second: "0-4"}}}
		if terminal {
			spec.EndTime = timestamppb.New(start.Add(4 * time.Second))
		}
		plan, err := builder.NewCompiledSpec(spec)
		if err != nil {
			t.Fatal(err)
		}
		cache := plan.NewSeekCache(2)
		for _, step := range []struct{ cursor, warn, limit int }{
			{-1, 3, 0}, {0, 3, 0}, {-1, 3, 0}, {-1, 4, 0}, {-1, 4, 2}, {-1, 4, 2}, {-1, 3, 0},
		} {
			warn, limit = step.warn, step.limit
			after := start.Add(time.Duration(step.cursor) * time.Second)
			want, wantErr := plan.GetNextTime("", after)
			got, err := cache.Seek(after, "")
			if got != want || err != wantErr {
				t.Fatalf("terminal %v, step %+v: got %v %v, want %v %v", terminal, step, got, err, want, wantErr)
			}
		}
	}
}

func TestSeekCacheCancellation(t *testing.T) {
	d, err := CompileJSON(`{"cronString":["@daily"]}`)
	if err != nil {
		t.Fatal(err)
	}
	after := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cache := d.NewSeekCache(1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cal := d.plan.calendar[0]
	year := cal.year
	cal.year = func(y int) bool { cancel(); return year(y) }
	if _, err := cache.SeekContext(ctx, after, ""); err != context.Canceled || len(cache.entries) != 0 {
		t.Fatalf("interrupted miss: %v", err)
	}
	cal.year = year
	if got, err := cache.Seek(after, ""); err != nil || !got.Next.Equal(after.AddDate(0, 0, 1)) {
		t.Fatalf("retry: %v %v", got, err)
	}
	it := cache.Iterator("seed", after)
	if _, err := it.NextContext(ctx); err != context.Canceled {
		t.Fatalf("canceled iterator: %v", err)
	}
	if got, err := it.Next(); err != nil || !got.Next.Equal(after.AddDate(0, 0, 1)) {
		t.Fatalf("iterator retry: %v %v", got, err)
	}
	if _, err := cache.SeekContext(ctx, after, ""); err != context.Canceled {
		t.Fatalf("canceled hit: %v", err)
	}
}

func BenchmarkSeekCache(b *testing.B) {
	for _, tc := range []struct {
		name, source string
		step         time.Duration
	}{
		{"weekly", `{"cronString":["0 8 * * MON"]}`, time.Minute},
		{"zoned", `{"timezoneName":"America/New_York","cronString":["30 1 * * *"],"jitter":"15s"}`, time.Minute},
		{"miss", `{"interval":[{"interval":"1s"}]}`, time.Second},
	} {
		d, err := CompileJSON(tc.source)
		if err != nil {
			b.Fatal(err)
		}
		base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		for _, cached := range []bool{false, true} {
			name := "direct"
			if cached {
				name = "cached"
			}
			b.Run(tc.name+"/"+name, func(b *testing.B) {
				cache := d.NewSeekCache(4)
				i := 0
				for b.Loop() {
					after := base.Add(time.Duration(i%60) * tc.step)
					seed := [2]string{"one", "two"}[i%2]
					var r GetNextTimeResult
					var err error
					if cached {
						r, err = cache.Seek(after, seed)
					} else {
						r, err = d.plan.GetNextTime(seed, after)
					}
					if err != nil || r.Next.IsZero() {
						b.Fatal(r, err)
					}
					i++
				}
			})
		}
	}
}
