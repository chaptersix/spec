// Package wall resolves civil labels in named IANA zones.
package wall

import "time"

// Bounds returns the first and last UTC copies of the given label. Treat
// label as UTC solely to carry its fields. No matching offset means a gap.
// The one-day offset bound applies to IANA zones, not arbitrary TZif data.
func Bounds(label time.Time, zone *time.Location) (first, last time.Time, ok bool) {
	if zone == time.UTC {
		return label, label, true
	}
	limit := label.Add(24 * time.Hour)
	for start := label.Add(-24 * time.Hour); !start.After(limit); {
		local := start.In(zone)
		_, end := local.ZoneBounds()
		if !end.IsZero() && !end.After(start) {
			// Go's POSIX tail can return a stale end on Dec 31 of a leap year.
			end = start.Truncate(24 * time.Hour).Add(24 * time.Hour)
		}
		_, off := local.Zone()
		candidate := label.Add(-time.Duration(off) * time.Second)
		if !candidate.Before(start) && (end.IsZero() || candidate.Before(end)) {
			if !ok {
				first = candidate
			}
			last, ok = candidate, true
		}
		if end.IsZero() {
			break
		}
		start = end
	}
	return
}
