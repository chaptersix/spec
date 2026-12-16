package scheduler

import "time"

// GapPolicy resolves missing local labels on calendar inclusions only.
type GapPolicy uint8

const (
	GapSkip          GapPolicy = iota
	GapShiftForward            // preserve position in the jump, moving forward
	GapShiftBackward           // preserve position in the jump, moving backward
	GapNextValid               // collapse every missing label to the transition instant
)

func (cc *compiledCalendar) next(after time.Time) time.Time {
	return cc.nextDuring(nil, after)
}

func (cc *compiledCalendar) nextDuring(cancel searchStop, after time.Time) time.Time {
	var best time.Time
	if !cc.onlyGaps {
		best = cc.nextFold(cancel, after)
	}
	if cc.gap == GapSkip {
		return best
	}

	// A jump of width d at T can contribute in [T,T+d), [T-d,T)
	// or exactly T. Inspect only transitions capable of beating best.
	// Two offsets each within a day of UTC differ by at most two days.
	const span = 48 * time.Hour
	start := after
	if cc.gap == GapShiftForward {
		start = start.Add(-span)
	}
	stop := time.Date(maxCalendarYear+1, 1, 3, 0, 0, 0, 0, time.UTC)
	if !best.IsZero() && best.Before(stop) {
		stop = best
	}
	if cc.gap == GapShiftBackward {
		stop = stop.Add(span)
	}
	for local := start.In(cc.tz); local.Before(stop); {
		if cancel.canceled() {
			return time.Time{}
		}
		_, end := local.ZoneBounds()
		if end.IsZero() {
			break
		}
		if !end.After(local) {
			// Go's POSIX tail may report a stale end on December 31.
			end = local.Truncate(24 * time.Hour).Add(24 * time.Hour)
		}
		if !end.Before(stop) {
			break
		}
		_, old := local.Zone()
		local = end.In(cc.tz)
		_, current := local.Zone()
		if current <= old {
			continue
		}
		t := cc.gapCandidate(cancel, after, local, old, current)
		if !t.IsZero() && (best.IsZero() || t.Before(best)) {
			best = t
			stop = best
			if cc.gap == GapShiftBackward {
				stop = stop.Add(span)
			}
		}
	}
	return best
}

// Search the missing labels with a virtual constant offset. Inverting the
// shift this way keeps the cursor in UTC and avoids enumerating dense gaps.
func (cc *compiledCalendar) gapCandidate(cancel searchStop, after, at time.Time, old, current int) time.Time {
	width := time.Duration(current-old) * time.Second
	begin, end, offset := at, at.Add(width), old
	if cc.gap == GapShiftBackward {
		begin, end, offset = at.Add(-width), at, current
	}
	if !after.Before(end) || cc.gap == GapNextValid && !after.Before(at) {
		return time.Time{}
	}
	if after.Before(begin) {
		after = begin.Add(-time.Second)
	}
	t := cc.nextAtOffset(cancel, after, time.Duration(offset)*time.Second)
	if t.IsZero() || !t.Before(end) {
		return time.Time{}
	}
	if cc.gap == GapNextValid {
		return at
	}
	return t
}
