package scheduler

import (
	"errors"
	"fmt"
	"github.com/chaptersix/spec/internal/wall"
	schedulepb "go.temporal.io/api/schedule/v1"
	"google.golang.org/protobuf/types/known/durationpb"
	"time"
)

var ErrInvalidSpec = errors.New("invalid schedule spec")
var ErrNoMatch = errors.New("no matching nominal time after cursor")

// SpecError identifies the customer's field before expansion or merging.
type SpecError struct {
	Path  string
	Cause error
}

func (e *SpecError) Error() string        { return e.Path + ": " + e.Cause.Error() }
func (e *SpecError) Unwrap() error        { return e.Cause }
func (e *SpecError) Is(target error) bool { return target == ErrInvalidSpec }
func invalid(path, msg string) error      { return &SpecError{path, errors.New(msg)} }

// VerifySpec checks the complete input, including each exclusion. It does
// not require a still-active schedule. Use VerifyAfter to require a witness.
func VerifySpec(s *schedulepb.ScheduleSpec) error { _, err := Compile(s); return err }
func (cs *CompiledSpec) VerifyAfter(seed string, after time.Time) (GetNextTimeResult, error) {
	if cs.fullyExcluded {
		return GetNextTimeResult{}, ErrNoMatch
	}
	r, err := cs.GetNextTime(seed, after)
	if err == nil && r.Next.IsZero() {
		err = ErrNoMatch
	}
	return r, err
}

func validDuration(d *durationpb.Duration) bool {
	return d == nil || d.CheckValid() == nil && d.AsDuration() >= 0 && durationpb.New(d.AsDuration()).Seconds == d.Seconds && durationpb.New(d.AsDuration()).Nanos == d.Nanos
}

func checkEnvelope(s *schedulepb.ScheduleSpec) error {
	if s == nil {
		return invalid("spec", "missing spec")
	}
	if len(s.CronString)+len(s.Interval)+len(s.Calendar)+len(s.StructuredCalendar) == 0 {
		return invalid("spec", "no inclusion rule")
	}
	if s.StartTime != nil && !s.StartTime.IsValid() {
		return invalid("startTime", "invalid timestamp")
	}
	if s.EndTime != nil && !s.EndTime.IsValid() {
		return invalid("endTime", "invalid timestamp")
	}
	if s.StartTime != nil && s.EndTime != nil && s.StartTime.AsTime().After(s.EndTime.AsTime()) {
		return invalid("endTime", "before startTime")
	}
	if !validDuration(s.Jitter) {
		return invalid("jitter", "invalid or negative duration")
	}
	return nil
}

func checkedCalendar(c *schedulepb.StructuredCalendarSpec, path string) (*compiledCalendar, error) {
	if c == nil {
		return nil, invalid(path, "nil calendar")
	}
	if err := ValidateStructuredCalendar(c); err != nil {
		return nil, &SpecError{path, err}
	}
	for _, f := range []struct {
		name   string
		ranges []*schedulepb.Range
	}{
		{"second", c.Second}, {"minute", c.Minute}, {"hour", c.Hour}, {"dayOfMonth", c.DayOfMonth}, {"month", c.Month}, {"dayOfWeek", c.DayOfWeek}} {
		if len(f.ranges) == 0 {
			return nil, invalid(path+"."+f.name, "at least one range required")
		}
	}
	cc := newCompiledCalendar(c, time.UTC)
	// Check civil feasibility independently of today's date and timezone gaps.
	// The explicit-year domain covers every leap/weekday combination.
	for year := minCalendarYear; year <= maxCalendarYear; year++ {
		if !cc.year(year) {
			continue
		}
		for m := 1; m <= 12; m++ {
			if !cc.month.has(m) {
				continue
			}
			for d := 1; d <= daysInMonth(time.Month(m), year); d++ {
				if cc.dayOfMonth.has(d) && cc.dayOfWeek.has(int(time.Date(year, time.Month(m), d, 0, 0, 0, 0, time.UTC).Weekday())) {
					return cc, nil
				}
			}
		}
	}
	return nil, invalid(path, "calendar has no possible civil date")
}

// compileInput reads each customer rule directly. Only the execution plan is
// merged. The original proto is never rewritten, cleaned, cloned or deduped.
func (b *SpecBuilder) compileInput(s *schedulepb.ScheduleSpec) (*CompiledSpec, error) {
	if err := checkEnvelope(s); err != nil {
		return nil, err
	}
	cs := &CompiledSpec{portableZones: b.portableZones, spec: s, warnIterations: b.warnIterations, maxIterations: b.maxIterations}
	var metadata []*schedulepb.StructuredCalendarSpec
	add := func(c *schedulepb.StructuredCalendarSpec, path string, exclude bool) error {
		cc, e := checkedCalendar(c, path)
		if e != nil {
			return e
		}
		if exclude {
			cs.excludes = append(cs.excludes, cc)
		} else {
			cs.calendar = append(cs.calendar, cc)
			metadata = append(metadata, c)
		}
		return nil
	}
	for _, group := range []struct {
		key     string
		cal     []*schedulepb.StructuredCalendarSpec
		exclude bool
	}{
		{"structuredCalendar", s.StructuredCalendar, false}, {"excludeStructuredCalendar", s.ExcludeStructuredCalendar, true}} {
		for i, c := range group.cal {
			if err := add(c, fmt.Sprintf("%s[%d]", group.key, i), group.exclude); err != nil {
				return nil, err
			}
		}
	}
	for _, group := range []struct {
		key     string
		cal     []*schedulepb.CalendarSpec
		exclude bool
	}{
		{"calendar", s.Calendar, false}, {"excludeCalendar", s.ExcludeCalendar, true}} {
		for i, c := range group.cal {
			path := fmt.Sprintf("%s[%d]", group.key, i)
			if c == nil {
				return nil, invalid(path, "nil calendar")
			}
			parsed, e := parseCalendarToStructured(c)
			if e != nil {
				return nil, &SpecError{path, e}
			}
			if e = add(parsed, path, group.exclude); e != nil {
				return nil, e
			}
		}
	}
	addInterval := func(iv *schedulepb.IntervalSpec, path string) error {
		if iv == nil || iv.Interval == nil || !validDuration(iv.Interval) || !validDuration(iv.Phase) {
			return invalid(path, "invalid interval or phase")
		}
		if err := validateInterval(iv); err != nil {
			return &SpecError{path, err}
		}
		cs.intervals = append(cs.intervals, compileInterval(iv))
		return nil
	}
	for i, iv := range s.Interval {
		if e := addInterval(iv, fmt.Sprintf("interval[%d]", i)); e != nil {
			return nil, e
		}
	}
	zone := s.TimezoneName
	var previous string
	for i, cron := range s.CronString {
		path := fmt.Sprintf("cronString[%d]", i)
		c, iv, z, e := parseCronWithZones(cron, b.portableZones)
		if e != nil {
			return nil, &SpecError{path, e}
		}
		if i > 0 && previous != z || z != "" && (zone != "" && z != zone || s.TimezoneData != nil) {
			return nil, &SpecError{path, errConflictingTimezoneNames}
		}
		previous = z
		if z != "" {
			zone = z
		}
		if iv != nil {
			e = addInterval(iv, path)
		} else {
			e = add(c, path, false)
		}
		if e != nil {
			return nil, e
		}
	}
	if b.portableZones && zone != "" && s.TimezoneData == nil && !wall.PortableName(zone) {
		return nil, invalid("timezoneName", "unsupported portable zone")
	}
	tz, err := b.loadTimezone(&schedulepb.ScheduleSpec{TimezoneName: zone, TimezoneData: s.TimezoneData})
	if err != nil {
		return nil, &SpecError{"timezoneName", err}
	}
	cs.tz = tz
	for _, c := range cs.calendar {
		c.tz = tz
		c.customZone = s.TimezoneData != nil
	}
	for _, c := range cs.excludes {
		c.tz = tz
	}
	cs.fullyExcluded = fullyExcluded(cs.calendar, cs.excludes, cs.intervals)
	cs.blocks = indexExclusions(cs.excludes)
	cs.calendar = mergeCalendars(cs.calendar, metadata)
	cs.fullDays = fullDays(cs.excludes)
	cs.denseUTC = cs.hasDenseUTCExclusions()
	if tz == time.UTC && len(cs.calendar) == 1 && len(cs.intervals) == 0 {
		cs.weeklyUTC = cs.calendar[0].weeklyPhase()
	}
	return cs, nil
}
