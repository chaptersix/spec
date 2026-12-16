package recurrence

import (
	"fmt"
	"math/bits"
	"strings"
	"time"

	"github.com/chaptersix/spec/internal/work"
)

// The subdaily frequency imposes an interval on its own field. Higher
// fields filter that grid, lower ones expand each surviving grid point.
type clock struct {
	hours, minutes, seconds uint64
	unit, step, anchor      int64
}

func parseClock(value string, max int) (uint64, error) {
	var mask uint64
	for token := range strings.SplitSeq(value, ",") {
		if len(token) == 0 || len(token) > 2 {
			return 0, fmt.Errorf("expected one or two digits")
		}
		n := 0
		for _, c := range token {
			if c < '0' || c > '9' {
				return 0, fmt.Errorf("invalid time value %q", token)
			}
			n = n*10 + int(c-'0')
		}
		if n > max || mask&(1<<n) != 0 {
			return 0, fmt.Errorf("invalid or duplicate time value %q", token)
		}
		mask |= 1 << n
	}
	return mask, nil
}

func (c *clock) init(r *rule, start time.Time) bool {
	switch r.freq {
	case "SECONDLY":
		c.unit = 1
	case "MINUTELY":
		c.unit = 60
	case "HOURLY":
		c.unit = 3600
	}
	h, m, s := start.Clock()
	for _, f := range []struct {
		mask         *uint64
		value, width int
		unit         int64
	}{
		{&c.hours, h, 24, 3600}, {&c.minutes, m, 60, 60}, {&c.seconds, s, 60, 1},
	} {
		if *f.mask == 0 {
			*f.mask = 1 << f.value
			if c.unit != 0 && c.unit <= f.unit {
				*f.mask = 1<<f.width - 1
			}
		}
		if *f.mask&(1<<f.value) == 0 {
			return false
		}
	}
	if c.unit != 0 {
		c.anchor = start.Unix() / c.unit
		c.step = int64(r.interval)
		// A phase dividing the field width is identical in every parent unit.
		switch {
		case c.unit == 1 && 60%c.step == 0:
			c.seconds &= c.aligned(0)
			c.unit = 0
		case c.unit == 60 && 60%c.step == 0:
			c.minutes &= c.aligned(0)
			c.unit = 0
		case c.unit == 3600 && 24%c.step == 0:
			c.hours &= c.aligned(0)
			c.unit = 0
		}
	}
	return true
}

// Aligned bits of a field beginning at the given absolute unit index.
func (c *clock) aligned(base int64) uint64 {
	first := (c.anchor - base) % c.step
	if first < 0 {
		first += c.step
	}
	mask := uint64(1) << first
	for stride := c.step; stride < 60; stride *= 2 {
		mask |= mask << stride
	}
	return mask
}

func low(n int64) uint64 { return uint64(1)<<n - 1 }

// Civil rank of the first product label at or after a second of day.
// Used for full-day counts and positional selection on calendar rules.
func (c *clock) rank(t int64) int {
	h, m, s := t/3600, t/60%60, t%60
	n := bits.OnesCount64(c.hours&low(h)) * bits.OnesCount64(c.minutes) * bits.OnesCount64(c.seconds)
	if c.hours&(1<<h) != 0 {
		n += bits.OnesCount64(c.minutes&low(m)) * bits.OnesCount64(c.seconds)
		if c.minutes&(1<<m) != 0 {
			n += bits.OnesCount64(c.seconds & low(s))
		}
	}
	return n
}

func bitAt(mask uint64, index int) int64 {
	for ; index > 0; index-- {
		mask &= mask - 1
	}
	return int64(bits.TrailingZeros64(mask))
}

// Consume a contiguous range of valid labels, returning the selected
// civil second when the zero-based skip falls within this range.
func (c *clock) pick(day, lo, hi int64, skip *int) (int64, bool) {
	if c.unit == 0 {
		first := c.rank(lo - day)
		n := c.rank(hi-day) - first
		if *skip >= n {
			*skip -= n
			return 0, false
		}
		index := first + *skip
		sec, min := bits.OnesCount64(c.seconds), bits.OnesCount64(c.minutes)
		return day + bitAt(c.hours, index/sec/min)*3600 + bitAt(c.minutes, index/sec%min)*60 + bitAt(c.seconds, index%sec), true
	}
	// The subdaily interval phase can change at each field boundary.
	// Intersect masks on demand, without materializing the day's labels.
	hours := c.hours & low((hi-day+3599)/3600) &^ low((lo-day)/3600)
	if c.unit == 3600 {
		hours &= c.aligned(day / 3600)
	}
	for ; hours != 0; hours &= hours - 1 {
		hour := day + bitAt(hours, 0)*3600
		minutes := c.minutes & low((min(hi, hour+3600)-hour+59)/60) &^ low((max(lo, hour)-hour)/60)
		if c.unit == 60 {
			minutes &= c.aligned(hour / 60)
		}
		if c.unit != 1 && lo <= hour && hi >= hour+3600 {
			n := bits.OnesCount64(minutes) * bits.OnesCount64(c.seconds)
			if *skip >= n {
				*skip -= n
				continue
			}
		}
		for minutes != 0 {
			minute := hour + bitAt(minutes, 0)*60
			seconds := c.seconds & low(min(hi, minute+60)-minute) &^ low(max(lo, minute)-minute)
			if c.unit == 1 {
				seconds &= c.aligned(minute)
			}
			if n := bits.OnesCount64(seconds); *skip < n {
				return minute + bitAt(seconds, *skip), true
			} else {
				*skip -= n
			}
			minutes &= minutes - 1
			// For large SECONDLY intervals, bypass intervening empty minutes.
			if c.unit == 1 && c.step > 60 {
				next := c.anchor + slots(c.anchor, c.step, minute+60)*c.step
				minutes &^= low((next - hour) / 60)
			}
		}
	}
	return 0, false
}

// A calendar bucket contains up to 31 selected dates. A subdaily bucket
// is one date with a possibly changing interval phase.
func (p *Plan) clockDays(i int) (int64, uint32) {
	start := p.start.Unix() / daySeconds * daySeconds
	switch p.rule.freq {
	case "HOURLY", "MINUTELY", "SECONDLY":
		return start + int64(i)*daySeconds, 1
	case "DAILY":
		day := start + int64(i)*int64(p.rule.interval)*daySeconds
		r := &p.rule
		if r.days == 0 && r.months == 0 && r.monthDays|r.fromEnd == 0 {
			return day, 1
		}
		date := time.Unix(day, 0).UTC()
		if r.days != 0 && r.days&(1<<date.Weekday()) == 0 || r.months != 0 && r.months&(1<<(date.Month()-1)) == 0 {
			return day, 0
		}
		if r.monthDays|r.fromEnd != 0 && r.monthDays&(1<<(date.Day()-1)) == 0 {
			days := date.AddDate(0, 1, -date.Day()).Day()
			if r.fromEnd&(1<<(days-date.Day())) == 0 {
				return day, 0
			}
		}
		return day, 1
	default:
		base, mask := p.dayMask(i)
		return base.Unix() / daySeconds * daySeconds, mask
	}
}

func (p *Plan) clockIndex(label int64) int {
	days := (label/daySeconds - p.start.Unix()/daySeconds)
	switch p.rule.freq {
	case "HOURLY", "MINUTELY", "SECONDLY":
		return int(days)
	case "DAILY":
		return int(days / int64(p.rule.interval))
	default:
		return p.index(time.Unix(label, 0).UTC())
	}
}

// Count only the portions outside gaps. Repeated wall labels appear once
// in the civil product, and resolveWall selects their first UTC copy.
func (c *clock) pickDates(base int64, dates uint32, floor int64, gaps *gapIterator, skip *int) (int64, bool) {
	for ; dates != 0; dates &= dates - 1 {
		work.Days.Add(1)
		day := base + int64(bits.TrailingZeros32(dates))*daySeconds
		if day >= horizon {
			break
		}
		lo, end := max(floor, day), day+daySeconds
		for lo < end {
			for gaps.end <= lo {
				gaps.advance(horizon)
			}
			if lo < gaps.begin {
				if label, ok := c.pick(day, lo, min(end, gaps.begin), skip); ok {
					return label, true
				}
			}
			lo = gaps.end
		}
	}
	return 0, false
}

func (c *clock) position(base int64, dates uint32, gaps gapIterator, pos int) (int64, bool) {
	if pos < 0 {
		// Count valid labels in the whole month before selecting from the end.
		remaining := 31 * daySeconds
		copyGaps := gaps
		c.pickDates(base, dates, base, &copyGaps, &remaining)
		pos += 31*daySeconds - remaining + 1
	}
	if pos <= 0 {
		return 0, false
	}
	skip := pos - 1
	return c.pickDates(base, dates, base, &gaps, &skip)
}

// clockSeek selects directly from the bucket containing the cursor. For
// the one-time COUNT cutoff the same operation skips whole ranges by rank.
func (p *Plan) clockSeek(floor int64, skip int) int64 {
	if floor >= horizon {
		return horizon
	}
	first, last := p.clockIndex(floor), p.clockIndex(horizon-1)
	base, _ := p.clockDays(first)
	g := gapIterator{zone: p.zone, cursor: base - daySeconds}
	g.advance(horizon)
	c := p.rule.clock
	for i := first; i <= last; i++ {
		if work.Enabled && (p.rule.freq == "MONTHLY" || p.rule.freq == "YEARLY") {
			work.Months.Add(1)
		}
		base, dates := p.clockDays(i)
		if dates == 0 {
			continue
		}
		if pos := p.rule.position; pos != 0 {
			for g.end <= base {
				g.advance(horizon)
			}
			if label, ok := c.position(base, dates, g, pos); ok && label >= floor {
				if skip == 0 {
					return label
				}
				skip--
			}
		} else if label, ok := c.pickDates(base, dates, floor, &g, &skip); ok {
			return label
		}
	}
	return horizon
}

func gcd(a, b int64) int64 {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// The date-free subdaily grid repeats after lcm(interval, units per
// day) units. In one complete cycle each clock label whose unit matches
// DTSTART modulo the gcd occurs exactly once. Count that subset using
// just one day's masks and skip entire cycles, even across DST.
func (p *Plan) skipCycles(start int64, skip int) (int64, int) {
	c := p.rule.clock
	if c.step == 0 || skip == 0 {
		return start, skip
	}
	span := int64(daySeconds)
	reduced := *c
	if c.unit != 0 {
		reduced.step = gcd(c.step, daySeconds/c.unit)
		span *= c.step / reduced.step
	}
	if span > horizon-start {
		return start, skip
	}
	day := start / daySeconds * daySeconds
	remaining := daySeconds
	// Count a full cycle before clipping it to the anchor. Reducing the
	// anchor keeps the minute jump in pick valid before the start time.
	if reduced.unit != 0 {
		reduced.anchor %= reduced.step
	}
	reduced.pick(day, day, day+daySeconds, &remaining)
	size := daySeconds - remaining
	cycles := min(int64(skip/size), (horizon-start)/span)
	if cycles == 0 {
		return start, skip
	}
	work.Cycles.Add(cycles)
	end := start + cycles*span
	skip -= int(cycles) * size
	g := gapIterator{zone: p.zone, cursor: start - daySeconds}
	for g.advance(end) && g.begin < end {
		for lo := max(start, g.begin); lo < min(g.end, end); {
			base := lo / daySeconds * daySeconds
			hi := min(base+daySeconds, g.end, end)
			missing := daySeconds
			c.pick(base, lo, hi, &missing)
			skip += daySeconds - missing
			lo = hi
		}
	}
	return end, skip
}

// If all days and all matching clock labels were present, could COUNT
// have been exhausted? This bound overestimates every supported grid.
func (p *Plan) mayExhaust(label int64) bool {
	start := p.start.Unix()
	limit := int64(p.rule.count)
	if label-start < limit {
		return false
	}
	days := label/daySeconds - start/daySeconds + 1
	if p.rule.freq == "DAILY" {
		days = (days-1)/int64(p.rule.interval) + 1
	}
	if p.rule.position != 0 {
		return int64(p.clockIndex(label))+1 > limit
	}
	return days*int64(p.rule.clock.rank(daySeconds)) > limit
}

func (p *Plan) clockPage(after time.Time, out []time.Time) []time.Time {
	// When the only filter selects one value of the frequency field,
	// both congruences share the anchor. Reuse the fixed-grid evaluator.
	c := p.rule.clock
	if c.hours == low(24) && bits.OnesCount64(c.seconds) == 1 {
		switch p.rule.freq {
		case "SECONDLY":
			if c.minutes == low(60) {
				return p.grid(after, out, c.step/gcd(c.step, 60)*60)
			}
		case "MINUTELY":
			if bits.OnesCount64(c.minutes) == 1 {
				return p.grid(after, out, c.step/gcd(c.step, 60)*3600)
			}
		}
	}
	start := p.start.Unix()
	floor := p.civilFloor(after)
	limit := horizon
	if !p.rule.until.IsZero() {
		limit = min(limit, p.rule.until.Unix()+daySeconds+1)
	}
	for floor < limit {
		label := p.clockSeek(floor, 0)
		if label >= limit {
			break
		}
		if p.bound != nil && p.mayExhaust(label) {
			p.bound.once.Do(func() { p.bound.last = p.clockSeek(p.skipCycles(start, p.rule.count-1)) })
			limit = min(limit, p.bound.last+1)
			if label >= limit {
				break
			}
		}
		t, ok := resolveWall(time.Unix(label, 0).UTC(), p.zone)
		if !p.rule.until.IsZero() && t.After(p.rule.until) {
			break
		}
		if ok && t.After(after) && !p.exclude[t] {
			out = append(out, t)
			if len(out) == cap(out) {
				break
			}
		}
		floor = label + 1
	}
	return out
}
