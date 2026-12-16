//go:build oracle

package scheduler

import (
	"testing"
	"time"
)

// Benchmark only. This compares raw calendar unions, without intervals, exclusions or jitter.
// A cached head is valid only for a strictly increasing, correct next-match function.
func oracleBatch(cals []*compiledCalendar, after time.Time, reuse bool, dst []time.Time) {
	heads := make([]time.Time, len(cals))
	for i := range dst {
		var best time.Time
		for j, c := range cals {
			if !reuse || i == 0 || (!heads[j].IsZero() && !heads[j].After(after)) {
				heads[j] = c.next(after)
			}
			if !heads[j].IsZero() && (best.IsZero() || heads[j].Before(best)) {
				best = heads[j]
			}
		}
		dst[i] = best
		if best.IsZero() {
			clear(dst[i:])
			return
		}
		after = best
	}
}
func BenchmarkCalendarUnion(b *testing.B) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		b.Fatal(err)
	}
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	dense := oracleDaily(loc, 0, 0)
	dense.hour = (1 << 24) - 1
	dense.minute = (1 << 60) - 1
	dense.second = (1 << 60) - 1
	sparse := oracleDaily(loc, 1, 0)
	sparse.year = func(y int) bool { return y == 2100 }
	daily := make([]*compiledCalendar, 32)
	for i := range daily {
		daily[i] = oracleDaily(loc, i%24, i)
	}
	for _, item := range []struct {
		name string
		cals []*compiledCalendar
	}{{"dense_plus_2100", []*compiledCalendar{dense, sparse}}, {"daily32", daily}} {
		var want, got [100]time.Time
		oracleBatch(item.cals, start, false, want[:])
		oracleBatch(item.cals, start, true, got[:])
		if want != got || want[99].IsZero() {
			b.Fatal("batch mismatch or exhausted")
		}
		for _, reuse := range []bool{false, true} {
			name := "rescan"
			if reuse {
				name = "reuse"
			}
			b.Run(item.name+"/"+name, func(b *testing.B) {
				for b.Loop() {
					oracleBatch(item.cals, start, reuse, got[:])
				}
			})
		}
	}
}
