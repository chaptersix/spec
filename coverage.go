package scheduler

import "time"

// A sufficient proof of total exclusion. Each inclusion must be contained
// in a single exclusion, including its year domain. Failure to prove coverage
// says nothing about whether a future match exists.
func fullyExcluded(in, ex []*compiledCalendar, ivs []compiledInterval) bool {
	if len(ex) == 0 {
		return false
	}
	if universalExclusion(ex) {
		return true
	}
	if len(ivs) > 0 {
		return false
	}
	for _, c := range in {
		covered := false
		for _, e := range ex {
			if c.month&^e.month == 0 && c.dayOfMonth&^e.dayOfMonth == 0 && c.dayOfWeek&^e.dayOfWeek == 0 && c.hour&^e.hour == 0 && c.minute&^e.minute == 0 && c.second&^e.second == 0 && coversYears(e, c) {
				covered = true
				break
			}
		}
		if !covered {
			return false
		}
	}
	return true
}

func coversYears(e, c *compiledCalendar) bool {
	if e.anyYear {
		return true
	}
	// Wildcards also match before 2000.
	if c.anyYear {
		return false
	}
	for year := minCalendarYear; year <= maxCalendarYear; year++ {
		if c.year(year) && !e.year(year) {
			return false
		}
	}
	return true
}

func (e *compiledCalendar) allDatesAndTimes() bool {
	return e.month == 8190 && e.dayOfMonth == 0xfffffffe && e.dayOfWeek == 127 &&
		e.allTimes()
}

func (e *compiledCalendar) allTimes() bool {
	return e.hour == (1<<24)-1 && e.minute == (1<<60)-1 && e.second == (1<<60)-1
}

func universalExclusion(ex []*compiledCalendar) bool {
	for _, e := range ex {
		if e.anyYear && e.allDatesAndTimes() {
			return true
		}
	}
	return false
}

// Return the final excluded second before the covered years or current offset end.
// Using a fixed offset within one zone period handles midnight folds and gaps.
func (cs *CompiledSpec) skipExcludedYear(stopSearch searchStop, t time.Time) time.Time {
	local := t.In(cs.tz)
	year := local.Year()
	for _, e := range cs.fullDays {
		if stopSearch.canceled() {
			return t
		}
		if !e.allDatesAndTimes() || !e.year(year) {
			continue
		}
		_, offset := local.Zone()
		_, end := local.ZoneBounds()
		// A fixed-offset tail can cross the entire covered range in one step.
		if end.IsZero() {
			for year < maxCalendarYear && e.year(year+1) {
				year++
			}
		}
		stop := time.Date(year+1, 1, 1, 0, 0, -offset, 0, time.UTC)
		if !end.IsZero() && end.Before(stop) {
			if !end.After(local) {
				// Match nextLiteral on the final UTC day of a POSIX leap year.
				end = local.Truncate(24 * time.Hour).Add(24 * time.Hour)
			}
			if end.Before(stop) {
				stop = end
			}
		}
		return stop.Add(-time.Second)
	}
	return t
}

// In UTC a wildcard calendar or a one-second interval supplies every raw
// tick, even when other sources tie it. Exclusions still use local dates.
func (cs *CompiledSpec) hasDenseUTCExclusions() bool {
	if cs.tz != time.UTC {
		return false
	}
	for _, e := range cs.fullDays {
		if !e.allTimes() {
			continue
		}
		for _, iv := range cs.intervals {
			if iv.every == 1 {
				return true
			}
		}
		for _, c := range cs.calendar {
			if c.anyYear && c.allDatesAndTimes() {
				return true
			}
		}
		break
	}
	return false
}

func (cs *CompiledSpec) skipExcludedUTC(stop searchStop, t time.Time) time.Time {
	for _, e := range cs.fullDays {
		if stop.canceled() {
			return t
		}
		if !e.allTimes() || !e.matches(t) {
			continue
		}
		last := t.Truncate(24 * time.Hour).Add(24*time.Hour - time.Second)
		if e.allDatesAndTimes() {
			last = cs.skipExcludedYear(stop, t)
		}
		if end := cs.spec.EndTime; end != nil && end.Seconds < last.Unix() {
			return time.Unix(end.Seconds, 0).UTC()
		}
		return last
	}
	return t
}

// fullDays builds skip proofs separately from the ordered exclusion matcher.
// Only calendars with identical date predicates may contribute to one proof.
func fullDays(rules []*compiledCalendar) []*compiledCalendar {
	if len(rules) < 2 {
		if len(rules) == 1 && rules[0].allTimes() {
			return rules
		}
		return nil
	}
	type dateKey struct {
		month, day, weekday fieldMask
		years               [2]uint64
		wildcard            bool
	}
	// Avoid grouping large lists of sparse rules that cannot cover a day.
	var union compiledCalendar
	for _, c := range rules {
		if !c.allTimes() {
			union.hour |= c.hour
			union.minute |= c.minute
			union.second |= c.second
		}
	}
	groups := make(map[dateKey][]*compiledCalendar)
	var days []*compiledCalendar
	for _, c := range rules {
		if c.allTimes() {
			days = append(days, c)
			continue
		}
		if !union.allTimes() {
			continue
		}
		key := dateKey{month: c.month, day: c.dayOfMonth, weekday: c.dayOfWeek, wildcard: c.anyYear}
		if !c.anyYear {
			for i := 0; i <= maxCalendarYear-minCalendarYear; i++ {
				if c.year(minCalendarYear + i) {
					key.years[i/64] |= 1 << (i % 64)
				}
			}
		}
		groups[key] = append(groups[key], c)
	}
	for _, group := range groups {
		if len(group) < 2 || !coversClock(group) {
			continue
		}
		proof := *group[0]
		proof.hour, proof.minute, proof.second = (1<<24)-1, (1<<60)-1, (1<<60)-1
		days = append(days, &proof)
	}
	return days
}

// Keep hour/minute correlation. OR-ing each field independently would
// incorrectly fill holes such as the second half of every odd minute.
func coversClock(group []*compiledCalendar) bool {
	for h := range 24 {
		var seconds [60]fieldMask
		for _, c := range group {
			if !c.hour.has(h) {
				continue
			}
			for m := c.minute; m != 0; m &= m - 1 {
				seconds[m.next(0)] |= c.second
			}
		}
		for _, s := range seconds {
			if s != (1<<60)-1 {
				return false
			}
		}
	}
	return true
}
