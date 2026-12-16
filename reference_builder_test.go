package scheduler

import schedulepb "go.temporal.io/api/schedule/v1"

// Characterize the old compiler only in tests that deliberately build
// malformed exclusions. Public builders always validate every field.
type uncheckedBuilder struct{ *SpecBuilder }

func referenceBuilder(warn, limit func() int) uncheckedBuilder {
	return uncheckedBuilder{NewSpecBuilder(warn, limit)}
}
func (b uncheckedBuilder) NewCompiledSpec(spec *schedulepb.ScheduleSpec) (*CompiledSpec, error) {
	spec, _, err := canonicalizeSpec(spec)
	if err != nil {
		return nil, err
	}

	// load timezone
	tz, err := b.loadTimezone(spec)
	if err != nil {
		return nil, err
	}

	// compile StructuredCalendarSpecs
	ccs := make([]*compiledCalendar, len(spec.StructuredCalendar))
	for i, structured := range spec.StructuredCalendar {
		ccs[i] = newCompiledCalendar(structured, tz)
		ccs[i].customZone = spec.TimezoneData != nil
	}

	// compile excludes
	excludes := make([]*compiledCalendar, len(spec.ExcludeStructuredCalendar))
	for i, excal := range spec.ExcludeStructuredCalendar {
		excludes[i] = newCompiledCalendar(excal, tz)
	}

	intervals := make([]compiledInterval, len(spec.Interval))
	for i, iv := range spec.Interval {
		intervals[i] = compileInterval(iv)
	}
	cspec := &CompiledSpec{intervals: intervals,
		blocks:         indexExclusions(excludes),
		spec:           spec,
		tz:             tz,
		calendar:       mergeCalendars(ccs, spec.StructuredCalendar),
		excludes:       excludes,
		warnIterations: b.warnIterations,
		maxIterations:  b.maxIterations,
	}

	return cspec, nil
}
