package scheduler

import (
	schedulepb "go.temporal.io/api/schedule/v1"
	"google.golang.org/protobuf/proto"
)

// Each pass unions exactly one dimension. The other dimensions must be
// identical, or a union could invent cross-products like Monday at 17:00.
func mergeCalendars(cals []*compiledCalendar, specs []*schedulepb.StructuredCalendarSpec) []*compiledCalendar {
	if len(cals) < 2 {
		return cals
	}
	type key struct {
		year   string
		fields [6]fieldMask
	}
	keys := make([]key, len(cals))
	for i, c := range cals {
		year, err := proto.MarshalOptions{Deterministic: true}.Marshal(&schedulepb.StructuredCalendarSpec{Year: specs[i].Year})
		if err != nil {
			return cals
		}
		keys[i] = key{string(year), [6]fieldMask{c.second, c.minute, c.hour, c.dayOfWeek, c.dayOfMonth, c.month}}
	}
	for field := range 6 {
		seen := make(map[key]int, len(keys))
		out := keys[:0]
		for i, k := range keys {
			group := k
			group.fields[field] = 0
			if j, ok := seen[group]; ok {
				out[j].fields[field] |= k.fields[field]
			} else {
				seen[group] = len(out)
				cals[len(out)] = cals[i]
				out = append(out, k)
			}
		}
		keys = out
	}
	for i, k := range keys {
		c := cals[i]
		c.second, c.minute, c.hour, c.dayOfWeek, c.dayOfMonth, c.month = k.fields[0], k.fields[1], k.fields[2], k.fields[3], k.fields[4], k.fields[5]
	}
	clear(cals[len(keys):])
	return cals[:len(keys)]
}
