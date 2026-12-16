package scheduler

import (
	"time"

	"github.com/chaptersix/spec/internal/wall"
	schedulepb "go.temporal.io/api/schedule/v1"
)

// FoldPolicy filters repeated local labels on calendar inclusions only.
// Intervals remain absolute.
type FoldPolicy uint8

const (
	FoldBoth FoldPolicy = iota
	FoldEarlier
	FoldLater
	FoldSkip
)

// CompileWithFold borrows the input just like Compile. Nondefault modes
// require named zones, because custom TZif offsets need not fit one day.
func CompileWithFold(input *schedulepb.ScheduleSpec, policy FoldPolicy) (*CompiledSpec, error) {
	return CompileWithDST(input, policy, GapSkip)
}

// CompileWithDST borrows input and resolves calendar inclusions before union.
// Exclusions match the actual local time of the resolved instant.
func CompileWithDST(input *schedulepb.ScheduleSpec, policy FoldPolicy, gap GapPolicy) (*CompiledSpec, error) {
	return CompileOptions{Fold: policy, Gap: gap}.Compile(input)
}

// CompileOptions selects native calendar policies. Zero values preserve Compile.
type CompileOptions struct {
	Fold FoldPolicy
	Gap  GapPolicy
	// PortableZones applies cron zone prefixes to @every and rejects host-only zone names.
	PortableZones bool
}

// Compile borrows the immutable input for the lifetime of the plan.
func (o CompileOptions) Compile(input *schedulepb.ScheduleSpec) (*CompiledSpec, error) {
	gap, policy := o.Gap, o.Fold
	if gap > GapNextValid {
		return nil, invalid("gap", "unknown gap policy")
	}
	if policy > FoldSkip {
		return nil, invalid("fold", "unknown fold policy")
	}
	cs, err := compileBorrowed(input, o.PortableZones)
	if err != nil {
		return nil, err
	}
	if (policy != FoldBoth || gap != GapSkip) && (input.TimezoneData != nil || cs.tz == time.Local) {
		field := "fold"
		if gap != GapSkip {
			field = "gap"
		}
		return nil, invalid(field, "requires an IANA zone or UTC")
	}
	if gap != GapSkip {
		start, end := time.Unix(0, 0).In(cs.tz).ZoneBounds()
		if start.IsZero() && end.IsZero() {
			gap = GapSkip
		}
	}
	if cs.fullyExcluded && (gap == GapSkip || universalExclusion(cs.excludes)) {
		return nil, ErrNoMatch
	}
	if policy != FoldBoth || gap != GapSkip {
		for _, c := range cs.calendar {
			c.fold, c.gap = policy, gap
			// A covered literal might move outside the exclusion in a gap.
			c.onlyGaps = cs.fullyExcluded && input.Jitter.AsDuration() < time.Millisecond
		}
		cs.fullyExcluded = false
	}
	return cs, nil
}

// Decide membership using both copies even when the cursor is between them.
// Filter before union, exclusions and jitter lookahead.
func (cc *compiledCalendar) nextFold(stop searchStop, after time.Time) time.Time {
	t := cc.nextLiteral(stop, after)
	if cc.fold == FoldBoth || cc.tz == time.UTC {
		return t
	}
	for !t.IsZero() {
		_, offset := t.Zone()
		label := t.UTC().Add(time.Duration(offset) * time.Second)
		first, last, ok := wall.Bounds(label, cc.tz)
		if ok && (first.Equal(last) || cc.fold == FoldEarlier && first.Equal(t) || cc.fold == FoldLater && last.Equal(t)) {
			return t
		}
		t = cc.nextLiteral(stop, t)
	}
	return t
}
