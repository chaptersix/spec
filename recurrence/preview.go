package recurrence

import (
	"fmt"
	"math/bits"
	"slices"
	"time"
)

// index selects an anchored bucket at or before a civil day. YEARLY has
// no positional selection in this profile, so stream it a month at a time
// and reuse the same 31-label buffer as MONTHLY.
func (p *Plan) index(day time.Time) int {
	if day.Before(p.start) {
		return 0
	}
	var periods int
	switch p.rule.freq {
	case "WEEKLY":
		days := int((day.Unix() - p.start.Unix()) / daySeconds)
		periods = (days + p.weekOffset()) / 7
	case "MONTHLY":
		periods = 12*(day.Year()-p.start.Year()) + int(day.Month()-p.start.Month())
	case "YEARLY":
		return 12*((day.Year()-p.start.Year())/p.rule.interval) + int(day.Month()-1)
	}
	return periods / p.rule.interval
}

func (p *Plan) weekOffset() int { return int(p.start.Weekday()-p.rule.weekStart+7) % 7 }

// Return a mask of matching weekdays for the month starting at base.
// Ordinals count calendar weekdays, even if a gap later removes a label.
// YEARLY without BYMONTH numbers weekdays over the entire year.
func (r *rule) weekdayMask(base time.Time, days int) uint32 {
	var mask uint32
	first, length := 0, days
	if r.ordinals != nil && r.freq == "YEARLY" && r.months == 0 {
		first = base.YearDay() - 1
		length = time.Date(base.Year(), 12, 31, 0, 0, 0, 0, time.UTC).YearDay()
	}
	start := int(base.Weekday())
	for i := 0; i < 7; i++ {
		day := (start + i) % 7
		if r.days&(1<<day) != 0 {
			mask |= 0x10204081 << i // every seventh day beginning at i
		} else if r.ordinals != nil {
			o := r.ordinals[day]
			if o.forward|o.reverse == 0 {
				continue
			}
			for j := i; j < days; j += 7 {
				pos := first + j
				if o.forward&(1<<(pos/7)) != 0 || o.reverse&(1<<((length-1-pos)/7)) != 0 {
					mask |= 1 << j
				}
			}
		}
	}
	return mask
}

// dayMask selects candidate dates before timezone and positional filtering.
func (p *Plan) dayMask(i int) (time.Time, uint32) {
	base := p.start
	mask := uint32(1)
	switch p.rule.freq {
	case "WEEKLY":
		base = base.AddDate(0, 0, i*p.rule.interval*7)
		if p.rule.days != 0 {
			base = base.AddDate(0, 0, -p.weekOffset())
			mask = (1 << 7) - 1
		}
	case "MONTHLY", "YEARLY":
		years, months := 0, i*p.rule.interval
		if p.rule.freq == "YEARLY" {
			years = (i / 12) * p.rule.interval
			months = i%12 - int(base.Month()-1)
		}
		monthIndex := (int(base.Month()-1) + months) % 12
		if p.rule.months != 0 && p.rule.months&(1<<monthIndex) == 0 {
			return base, 0
		}
		base = base.AddDate(years, months, 1-base.Day())
		days := base.AddDate(0, 1, -1).Day()
		mask = (1 << days) - 1
		if p.rule.monthDays|p.rule.fromEnd != 0 {
			// Align -1 with the last day. Positive and negative aliases
			// count once even when they identify the same civil day.
			mask &= p.rule.monthDays | bits.Reverse32(p.rule.fromEnd)>>(32-days)
		}
	}
	if p.rule.hasWeekdays() {
		mask &= p.rule.weekdayMask(base, base.AddDate(0, 1, -1).Day())
	}
	return base, mask
}

// Positional selection follows gap removal, before COUNT or exclusions.
func (p *Plan) bucket(i int, buf *[31]time.Time) []time.Time {
	base, mask := p.dayMask(i)
	out := buf[:0]
	for ; mask != 0; mask &= mask - 1 {
		w := base.AddDate(0, 0, bits.TrailingZeros32(mask))
		if w.Year() > maxYear {
			continue
		}
		if t, ok := resolveWall(w, p.zone); ok {
			out = append(out, t)
		}
	}
	if pos := p.rule.position; pos != 0 {
		j := pos - 1
		if pos < 0 {
			j = len(out) + pos
		}
		if j < 0 || j >= len(out) {
			return nil
		}
		return out[j : j+1]
	}
	return out
}

// Preview returns up to count UTC instants strictly after the supplied cursor.
// Exhaustion in the supported civil range (2000–2100) is successful. The rule
// consumes COUNT before EXDATE removes occurrences. RDATE is independent.
func (p *Plan) Preview(after time.Time, count int) ([]time.Time, error) {
	if count < 1 || count > 100 {
		return nil, fmt.Errorf("count must be 1 to 100")
	}
	if after.Unix() > horizon+daySeconds {
		return []time.Time{}, nil
	}
	out := p.rulePage(after, make([]time.Time, 0, count))
	// Merging just the first count survivors from each stream is sufficient.
	n := len(out)
	for _, t := range p.extra {
		if t.After(after) && !p.exclude[t] {
			out = append(out, t)
			if len(out) == n+count {
				break
			}
		}
	}
	if len(p.extra) != 0 {
		slices.SortFunc(out, time.Time.Compare)
		out = slices.Compact(out)
		out = out[:min(count, len(out))]
	}
	return out, nil
}

// Next returns the earliest UTC occurrence strictly after the cursor,
// or a zero time and false on exhaustion. It needs no heap result buffer.
func (p *Plan) Next(after time.Time) (time.Time, bool) {
	if after.Unix() > horizon+daySeconds {
		return time.Time{}, false
	}
	var buf [1]time.Time
	out := p.rulePage(after, buf[:0])
	for _, t := range p.extra {
		if len(out) > 0 && !t.Before(out[0]) {
			break
		}
		if t.After(after) && !p.exclude[t] {
			return t, true
		}
	}
	return buf[0], len(out) != 0
}

func (p *Plan) rulePage(after time.Time, out []time.Time) []time.Time {
	if p.rule.clock != nil {
		return p.clockPage(after, out)
	}
	switch p.rule.freq {
	case "SECONDLY":
		out = p.grid(after, out, int64(p.rule.interval))
	case "MINUTELY":
		out = p.grid(after, out, int64(p.rule.interval)*60)
	case "HOURLY":
		out = p.grid(after, out, int64(p.rule.interval)*3600)
	case "DAILY":
		out = p.grid(after, out, int64(p.rule.interval)*daySeconds)
	default:
		out = p.calendar(after, out)
	}
	return out
}

func (p *Plan) calendar(after time.Time, out []time.Time) []time.Time {
	i := p.index(after.UTC().Add(-24 * time.Hour))
	limit := p.index(time.Unix(horizon-1, 0).UTC())
	start, _ := resolveWall(p.start, p.zone)
	end := p.rule.until
	var buf [31]time.Time
	for ; i <= limit; i++ {
		// A week or month can contribute at most this many slots. Defer
		// computing a bound when the page is clearly before exhaustion.
		if p.bound != nil && end.IsZero() && (i+1)*31 > p.rule.count {
			p.bound.once.Do(func() { p.bound.last = p.calendarEnd() })
			if p.bound.last < horizon {
				end, _ = resolveWall(time.Unix(p.bound.last, 0).UTC(), p.zone)
				if !after.Before(end) {
					break
				}
			}
		}
		for _, t := range p.bucket(i, &buf) {
			if t.Before(start) {
				continue
			}
			if !end.IsZero() && t.After(end) {
				return out
			}
			if t.After(after) && !p.exclude[t] {
				out = append(out, t)
				if len(out) == cap(out) {
					return out
				}
			}
		}
	}
	return out
}

func (p *Plan) civilFloor(after time.Time) int64 {
	start := p.start.Unix()
	if after.Unix() >= start-daySeconds {
		local := after.In(p.zone)
		_, offset := local.Zone()
		floor := after.Unix() + int64(offset) + 1
		// In a second fold copy the whole repeated region was already
		// consumed in the first copy, including labels later on the clock.
		begin, _ := local.ZoneBounds()
		if !begin.IsZero() && after.Sub(begin) < 48*time.Hour {
			_, old := begin.Add(-time.Second).In(p.zone).Zone()
			floor = max(floor, begin.Unix()+int64(old))
		}
		return max(start, floor)
	}
	return start
}

func (p *Plan) grid(after time.Time, out []time.Time, step int64) []time.Time {
	start := p.start.Unix()
	label := start + slots(start, step, p.civilFloor(after))*step
	limit := horizon
	if !p.rule.until.IsZero() {
		limit = min(limit, p.rule.until.Unix()+daySeconds+1)
	}
	for label < limit {
		if p.bound != nil && (label-start)/step >= int64(p.rule.count) {
			p.bound.once.Do(func() { p.bound.last = p.gridEnd(step) })
			limit = min(limit, p.bound.last+1)
			if label >= limit {
				break
			}
		}
		t, ok := resolveWall(time.Unix(label, 0).UTC(), p.zone)
		if !ok {
			// Advance directly to the first aligned label beyond a clock gap.
			g := gapIterator{zone: p.zone, cursor: label - daySeconds}
			for g.advance(label) && g.end <= label {
			}
			label = start + slots(start, step, g.end)*step
			continue
		}
		if !p.rule.until.IsZero() && t.After(p.rule.until) {
			break
		}
		if t.After(after) && !p.exclude[t] {
			out = append(out, t)
			if len(out) == cap(out) {
				break
			}
		}
		label += step
	}
	return out
}
