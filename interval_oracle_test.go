package scheduler

import (
	schedulepb "go.temporal.io/api/schedule/v1"
	"google.golang.org/protobuf/types/known/durationpb"
	"testing"
	"time"
)

// Use Euclidean residue, not the production quotient. Include the second just before
// the epoch since GetNextTime permits it when StartTime is unset or the epoch.
func TestIntervalLatticeOracle(t *testing.T) {
	for _, iv := range []int64{1, 2, 7, 60, 3600, 86400, 604800, 2522880000} {
		for _, phase := range []int64{0, iv / 2, iv - 1, 3 * iv / 4} {
			spec := &schedulepb.IntervalSpec{Interval: durationpb.New(time.Duration(iv)*time.Second + 800*time.Millisecond), Phase: durationpb.New(time.Duration(phase)*time.Second + 123*time.Millisecond)}
			for _, ts := range []int64{-1, 0, 1, phase - 1, phase, phase + 1, 1772953199, 1793512799, 4102444799} {
				candidate := ts + 1
				want := candidate + ((phase-candidate)%iv+iv)%iv
				if got := compileInterval(spec).next(ts); got != want {
					t.Errorf("after=%d every=%d phase=%d got=%d want=%d", ts, iv, phase, got, want)
				}
			}
		}
	}
}
