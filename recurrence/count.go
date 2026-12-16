package recurrence

import (
	"math/bits"
	"sync"
	"time"

	"github.com/chaptersix/spec/internal/work"
)

// COUNT is equivalent to an inclusive bound on the RRULE stream. Determine
// that bound only if a query can reach it. Keep one scalar per counted
// plan, independent of the number of results or the length of the horizon.
type cutoff struct {
	once sync.Once
	last int64
}

const daySeconds = 86400

var horizon = time.Date(maxYear+1, 1, 1, 0, 0, 0, 0, time.UTC).Unix()

// gapIterator walks offset increases as half-open civil spans in Unix
// seconds. The timestamps carry wall fields, not physical UTC instants.
type gapIterator struct {
	zone               *time.Location
	cursor, begin, end int64
}

func (g *gapIterator) advance(limit int64) bool {
	for g.cursor <= limit+daySeconds {
		local := time.Unix(g.cursor, 0).In(g.zone)
		_, until := local.ZoneBounds()
		if until.IsZero() {
			break
		}
		if !until.After(local) {
			// The Go POSIX tail can return a stale end on leap-year Dec 31.
			until = local.Truncate(24 * time.Hour).Add(24 * time.Hour)
		}
		work.Transitions.Add(1)
		_, old := local.Zone()
		_, next := until.In(g.zone).Zone()
		g.cursor = until.Unix()
		if next > old {
			g.begin, g.end = g.cursor+int64(old), g.cursor+int64(next)
			return true
		}
	}
	g.begin, g.end = horizon+daySeconds, horizon+daySeconds
	return false
}

// Count slots from a fixed civil grid before a given wall second.
func slots(start, step, stop int64) int64 {
	if stop <= start {
		return 0
	}
	return (stop - start + step - 1) / step
}

// Missing grid points consume no COUNT. Extend the nominal last slot by
// exactly the number of grid points in each intervening gap.
func (p *Plan) gridEnd(step int64) int64 {
	start := p.start.Unix()
	last := start + (int64(p.rule.count)-1)*step
	g := gapIterator{zone: p.zone, cursor: start - daySeconds}
	for last < horizon && g.advance(last) && g.begin <= last {
		skipped := slots(start, step, g.end) - slots(start, step, g.begin)
		last += skipped * step
	}
	return last
}

// Every active week repeats the same weekday mask. Select the terminal
// label by quotient and remainder, correcting its rank only for dates in
// timezone gaps. Include selected days before DTSTART in the initial rank.
func (p *Plan) weeklyEnd() int64 {
	base, mask := p.dayMask(0)
	start, first := p.start.Unix(), base.Unix()
	width := bits.OnesCount32(mask)
	rank := p.rule.count - 1 + bits.OnesCount32(mask&((1<<slots(first, daySeconds, start))-1))
	period := int64(7 * p.rule.interval)
	selectDay := func() int64 {
		day := int64(rank/width)*period + int64(bits.TrailingZeros32(nth(mask, rank%width+1)))
		return first + day*daySeconds
	}
	last := selectDay()
	g := gapIterator{zone: p.zone, cursor: start - daySeconds}
	for last < horizon && g.advance(last) && g.begin <= last {
		for day := slots(first, daySeconds, max(start, g.begin)); day < slots(first, daySeconds, g.end); day++ {
			if mask&(1<<(day%period)) != 0 {
				rank++
			}
		}
		last = selectDay()
	}
	return min(last, horizon)
}

// Count masks rather than expanding prior instances. A BYSETPOS selector
// sees the surviving dates in the whole month, even the partial first one.
func (p *Plan) calendarEnd() int64 {
	if p.rule.freq == "WEEKLY" {
		return p.weeklyEnd()
	}
	start := p.start.Unix()
	firstBucket, _ := p.dayMask(p.index(p.start))
	g := gapIterator{zone: p.zone, cursor: firstBucket.Unix() - daySeconds}
	g.advance(horizon)
	remaining := p.rule.count
	limit := p.index(time.Unix(horizon-1, 0).UTC())
	for i := p.index(p.start); i <= limit; i++ {
		base, mask := p.dayMask(i)
		if mask == 0 {
			continue
		}
		first := base.Unix()
		last := first + int64(bits.Len32(mask)-1)*daySeconds
		for g.begin <= last {
			lo := slots(first, daySeconds, g.begin)
			hi := slots(first, daySeconds, g.end)
			mask &^= (uint32(1)<<hi - 1) &^ (uint32(1)<<lo - 1)
			if g.end > last {
				break
			}
			g.advance(horizon)
		}
		if pos := p.rule.position; pos != 0 {
			if pos < 0 {
				pos = bits.OnesCount32(mask) + 1 + pos
			}
			mask = nth(mask, pos)
		}
		mask &^= uint32(1)<<slots(first, daySeconds, start) - 1
		if n := bits.OnesCount32(mask); remaining > n {
			remaining -= n
		} else {
			return first + int64(bits.TrailingZeros32(nth(mask, remaining)))*daySeconds
		}
	}
	return horizon
}

func nth(mask uint32, n int) uint32 {
	if n < 1 {
		return 0
	}
	for ; n > 1 && mask != 0; n-- {
		mask &= mask - 1
	}
	return mask & -mask
}
