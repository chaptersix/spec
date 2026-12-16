package scheduler

import (
	"math/bits"
	"time"
)

// Each bit identifies one complete exclude calendar. AND preserves the
// correlation between fields. Year predicates can include arbitrary ranges.
type exclusionBlock struct {
	month          [13]uint64
	day            [32]uint64
	weekday        [7]uint64
	hour           [24]uint64
	minute, second [60]uint64
}

func indexExclusions(cals []*compiledCalendar) []exclusionBlock {
	if len(cals) < 8 {
		return nil
	}
	blocks := make([]exclusionBlock, (len(cals)+63)/64)
	for i, c := range cals {
		b := &blocks[i/64]
		add := func(dst []uint64, m fieldMask) {
			for m != 0 {
				j := bits.TrailingZeros64(uint64(m))
				if j < len(dst) {
					dst[j] |= 1 << (i % 64)
				}
				m &= m - 1
			}
		}
		add(b.month[:], c.month)
		add(b.day[:], c.dayOfMonth)
		add(b.weekday[:], c.dayOfWeek)
		add(b.hour[:], c.hour)
		add(b.minute[:], c.minute)
		add(b.second[:], c.second)
	}
	return blocks
}

func (cs *CompiledSpec) indexedExclusion(stop searchStop, t time.Time) bool {
	local := t.In(cs.tz)
	y, m, d := local.Date()
	h, min, s := local.Clock()
	w := local.Weekday()
	for i := range cs.blocks {
		if stop.canceled() {
			return false
		}
		b := &cs.blocks[i]
		mask := b.month[m] & b.day[d] & b.weekday[w] & b.hour[h] & b.minute[min] & b.second[s]
		for mask != 0 {
			j := bits.TrailingZeros64(mask)
			if cs.excludes[64*i+j].year(y) {
				return true
			}
			mask &= mask - 1
		}
	}
	return false
}
