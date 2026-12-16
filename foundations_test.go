package scheduler

import (
	"encoding/hex"
	"testing"
	"time"

	"github.com/dgryski/go-farm"
)

// Check the date helpers over one Gregorian cycle, independent of the
// evaluator's narrower explicit-year range. January 1, 2000 was a Saturday.
func TestGregorianCycle(t *testing.T) {
	const cycle = 146097
	first := time.Date(2000, time.January, 1, 0, 0, 0, 0, time.UTC).Unix()
	elapsed := 0
	for y := 2000; y < 2400; y++ {
		for m := time.January; m <= time.December; m++ {
			for d := 1; d <= daysInMonth(m, y); d++ {
				instant := time.Unix(first+int64(elapsed)*86400, 0).UTC()
				yy, mm, dd := instant.Date()
				want := time.Weekday((int(time.Saturday) + elapsed) % 7)
				if yy != y || mm != m || dd != d || instant.Weekday() != want {
					t.Fatalf("day %d: got %v, want %d-%02d-%02d %s", elapsed, instant, y, m, d, want)
				}
				elapsed++
			}
		}
	}
	if elapsed != cycle {
		t.Fatalf("Gregorian cycle has %d days, want %d", elapsed, cycle)
	}
}

// These bytes are shared with Rust. If a new Go release changes the encoding,
// preserve this input to FarmHash until an explicit compatibility decision.
func TestUTCJitterEncoding(t *testing.T) {
	nominal := time.Unix(1767225660, 0).UTC()
	b, err := nominal.AppendBinary(nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := hex.EncodeToString(b); got != "010000000ee0e7b03c00000000ffff" {
		t.Fatalf("UTC jitter encoding changed: %s", got)
	}
	if got := farm.Fingerprint32(append(b, "test"...)); got != 1864954425 {
		t.Fatalf("fingerprint changed: %d", got)
	}
	got := new(CompiledSpec).addJitter("test", nominal, 17*time.Second, nil)
	if got.Sub(nominal) != 7381*time.Millisecond {
		t.Fatalf("unexpected jitter %v", got.Sub(nominal))
	}
}
