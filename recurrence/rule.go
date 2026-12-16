// Package recurrence evaluates a deliberately bounded iCalendar profile.
// The original document is retained. All calculations use private derived data.
package recurrence

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// Plan is immutable after compilation and may be queried concurrently.
type Plan struct {
	source  string
	zone    *time.Location
	start   time.Time // UTC-labelled civil fields, independent of the zone
	rule    rule
	extra   []time.Time
	exclude map[time.Time]bool
	bound   *cutoff
}

// Source returns the exact fragment supplied to Compile, including line endings.
func (p *Plan) Source() string { return p.source }

func weekday(s string) (time.Weekday, error) {
	for d, name := range [...]string{"SU", "MO", "TU", "WE", "TH", "FR", "SA"} {
		if s == name {
			return time.Weekday(d), nil
		}
	}
	return 0, fmt.Errorf("invalid weekday %q", s)
}

const (
	minYear = 2000
	maxYear = 2100
)

type rule struct {
	freq                      string
	interval, count, position int
	until                     time.Time
	weekStart                 time.Weekday
	days                      uint8
	ordinals                  *[7]weekdayOrdinals
	months                    uint16
	monthDays, fromEnd        uint32
	clock                     *clock
}

func decimal(s string, max int) (int, error) {
	if len(s) == 0 || len(s) > 9 {
		return 0, fmt.Errorf("expected 1 to 9 decimal digits")
	}
	n := 0
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return 0, fmt.Errorf("invalid decimal %q", s)
		}
		n = n*10 + int(s[i]-'0')
	}
	if n == 0 || n > max {
		return 0, fmt.Errorf("expected 1 to %d", max)
	}
	return n, nil
}

// Parse the fields in UTC to prevent normalization of an explicit gap by time.Date.
func parseWall(s string, utc bool) (time.Time, error) {
	layout := "20060102T150405"
	if utc {
		layout += "Z"
	}
	t, err := time.Parse(layout, s)
	if len(s) != len(layout) || err != nil || t.Year() < minYear || t.Year() > maxYear {
		return time.Time{}, fmt.Errorf("expected %s in years %d to %d", layout, minYear, maxYear)
	}
	return t, nil
}

// Keep the common case (plain weekdays) inline. In ordinal lists the
// least significant bit denotes the first or last occurrence respectively.
type weekdayOrdinals struct{ forward, reverse uint64 }

func (r *rule) parseDays(s string) error {
	for token := range strings.SplitSeq(s, ",") {
		if len(token) < 2 {
			return fmt.Errorf("invalid weekday %q", token)
		}
		d, err := weekday(token[len(token)-2:])
		if err != nil {
			return err
		}
		if len(token) == 2 {
			if r.days&(1<<d) != 0 {
				return fmt.Errorf("duplicate weekday %s", token)
			}
			r.days |= 1 << d
			continue
		}
		digits := token[:len(token)-2]
		if digits[0] == '-' || digits[0] == '+' {
			digits = digits[1:]
		}
		n, err := decimal(digits, 53)
		if err != nil || len(digits) > 2 {
			return fmt.Errorf("invalid weekday ordinal %q", token)
		}
		if r.ordinals == nil {
			r.ordinals = new([7]weekdayOrdinals)
		}
		mask := &r.ordinals[d].forward
		if token[0] == '-' {
			mask = &r.ordinals[d].reverse
		}
		bit := uint64(1) << (n - 1)
		if *mask&bit != 0 {
			return fmt.Errorf("duplicate weekday ordinal %q", token)
		}
		*mask |= bit
	}
	return nil
}

func (r *rule) hasWeekdays() bool { return r.days != 0 || r.ordinals != nil }

// Month and month-day lists permit one or two digits per item. Keep
// reverse ordinals separate until the length of the month is known.
func parseOrdinals(s string, signed bool) (forward, reverse uint32, err error) {
	limit := 12
	if signed {
		limit = 31
	}
	for part := range strings.SplitSeq(s, ",") {
		mask := &forward
		digits := part
		if signed && len(part) > 0 {
			switch part[0] {
			case '-':
				mask = &reverse
				digits = part[1:]
			case '+':
				digits = part[1:]
			}
		}
		n, err := decimal(digits, limit)
		if err != nil || len(digits) > 2 {
			return 0, 0, fmt.Errorf("invalid ordinal %q", part)
		}
		bit := uint32(1) << (n - 1)
		if *mask&bit != 0 {
			return 0, 0, fmt.Errorf("duplicate ordinal %q", part)
		}
		*mask |= bit
	}
	return forward, reverse, nil
}

func parseRule(value string) (rule, error) {
	r := rule{interval: 1, weekStart: time.Monday}
	seen := map[string]bool{}
	for part := range strings.SplitSeq(value, ";") {
		k, v, ok := strings.Cut(part, "=")
		if !ok || v == "" || seen[k] {
			return rule{}, fmt.Errorf("invalid or repeated part %q", k)
		}
		seen[k] = true
		var err error
		switch k {
		case "FREQ":
			switch v {
			case "SECONDLY", "MINUTELY", "HOURLY", "DAILY", "WEEKLY", "MONTHLY", "YEARLY":
				r.freq = v
			default:
				return rule{}, fmt.Errorf("unsupported FREQ %q", v)
			}
		case "INTERVAL":
			r.interval, err = decimal(v, 9999)
		case "COUNT":
			r.count, err = decimal(v, 1000000)
		case "UNTIL":
			r.until, err = parseWall(v, true)
		case "WKST":
			r.weekStart, err = weekday(v)
		case "BYMONTH":
			var months uint32
			months, _, err = parseOrdinals(v, false)
			r.months = uint16(months)
		case "BYMONTHDAY":
			r.monthDays, r.fromEnd, err = parseOrdinals(v, true)
		case "BYHOUR", "BYMINUTE", "BYSECOND":
			if r.clock == nil {
				r.clock = new(clock)
			}
			switch k {
			case "BYHOUR":
				r.clock.hours, err = parseClock(v, 23)
			case "BYMINUTE":
				r.clock.minutes, err = parseClock(v, 59)
			case "BYSECOND":
				r.clock.seconds, err = parseClock(v, 59)
			}
		case "BYDAY":
			err = r.parseDays(v)
		case "BYSETPOS":
			digits, negative := strings.CutPrefix(v, "-")
			r.position, err = decimal(digits, 31)
			if negative {
				r.position = -r.position
			}
		default:
			return rule{}, fmt.Errorf("unsupported part %q", k)
		}
		if err != nil {
			return rule{}, fmt.Errorf("%s: %w", k, err)
		}
	}
	switch {
	case r.freq == "":
		return rule{}, fmt.Errorf("missing FREQ")
	case r.count != 0 && !r.until.IsZero():
		return rule{}, fmt.Errorf("COUNT and UNTIL are mutually exclusive")
	case seen["WKST"] && r.freq != "WEEKLY":
		return rule{}, fmt.Errorf("WKST requires WEEKLY")
	case r.ordinals != nil && r.freq != "MONTHLY" && r.freq != "YEARLY":
		return rule{}, fmt.Errorf("numbered BYDAY requires MONTHLY or YEARLY")
	case r.days != 0 && r.freq != "DAILY" && r.freq != "WEEKLY" && r.freq != "MONTHLY" && r.freq != "YEARLY":
		return rule{}, fmt.Errorf("BYDAY requires DAILY, WEEKLY, MONTHLY or YEARLY")
	case (seen["BYMONTH"] || seen["BYMONTHDAY"]) && r.freq != "DAILY" && r.freq != "MONTHLY" && r.freq != "YEARLY":
		return rule{}, fmt.Errorf("BYMONTH and BYMONTHDAY require DAILY, MONTHLY or YEARLY")
	case r.position != 0 && (r.freq != "MONTHLY" || (r.clock == nil && !r.hasWeekdays() && !seen["BYMONTHDAY"])):
		return rule{}, fmt.Errorf("BYSETPOS requires MONTHLY with a weekday, month day or time selector")
	}
	return r, nil
}

// Compile accepts a DTSTART, one RRULE and optional RDATE and EXDATE lists.
// Only explicit UTC or one common TZID is supported. Each time must be valid
// in its zone. The bounded profile rejects unsupported and duplicate fields.
func Compile(source string) (*Plan, error) {
	if len(source) > 16<<10 {
		return nil, fmt.Errorf("fragment exceeds 16 KiB")
	}
	for _, ch := range source {
		if ch != '\n' && ch != '\r' && (ch < '!' || ch > '~') {
			return nil, fmt.Errorf("unexpected whitespace or non-ASCII character")
		}
	}
	lines := strings.Split(strings.TrimSuffix(strings.ReplaceAll(source, "\r\n", "\n"), "\n"), "\n")
	var start, rr, tzid string
	for _, line := range lines {
		key, val, ok := strings.Cut(line, ":")
		if !ok || val == "" || strings.Contains(line, "\r") {
			return nil, fmt.Errorf("invalid property")
		}
		prop, params, hasParams := strings.Cut(key, ";")
		switch prop {
		case "DTSTART":
			if start != "" {
				return nil, fmt.Errorf("duplicate DTSTART")
			}
			start = val
			if hasParams {
				var valid bool
				tzid, valid = strings.CutPrefix(params, "TZID=")
				if !valid || tzid == "" || strings.Contains(tzid, ";") {
					return nil, fmt.Errorf("invalid DTSTART parameter")
				}
			}
		case "RRULE":
			if rr != "" || hasParams {
				return nil, fmt.Errorf("invalid or duplicate RRULE")
			}
			rr = val
		case "RDATE", "EXDATE": // parse lists once the zone is known
		default:
			return nil, fmt.Errorf("unsupported property %q", prop)
		}
	}
	if rr == "" || start == "" {
		return nil, fmt.Errorf("DTSTART and RRULE required")
	}
	r, err := parseRule(rr)
	if err != nil {
		return nil, fmt.Errorf("RRULE: %w", err)
	}
	wall, err := parseWall(start, tzid == "")
	if err != nil {
		return nil, fmt.Errorf("DTSTART: %w", err)
	}
	zone := time.UTC
	suffix := ""
	if tzid != "" {
		zone, err = loadZone(tzid)
		if err != nil {
			return nil, fmt.Errorf("TZID: %w", err)
		}
		suffix = ";TZID=" + tzid
	}
	instant, ok := resolveWall(wall, zone)
	if !ok {
		return nil, fmt.Errorf("DTSTART in a gap")
	}
	if !r.until.IsZero() && r.until.Before(instant) {
		return nil, fmt.Errorf("UNTIL earlier than DTSTART")
	}
	// A yearly BYDAY or BYMONTHDAY without BYMONTH expands across all months.
	// Otherwise omitted month and day selectors inherit DTSTART.
	if r.freq == "YEARLY" && r.months == 0 && !r.hasWeekdays() && r.monthDays|r.fromEnd == 0 {
		r.months = 1 << (wall.Month() - 1)
	}
	if (r.freq == "MONTHLY" || r.freq == "YEARLY") && !r.hasWeekdays() && r.monthDays|r.fromEnd == 0 {
		r.monthDays = 1 << (wall.Day() - 1)
	}
	if r.freq == "DAILY" && (r.days != 0 || r.months != 0 || r.monthDays|r.fromEnd != 0) && r.clock == nil {
		r.clock = new(clock)
	}
	if r.clock != nil && !r.clock.init(&r, wall) {
		return nil, fmt.Errorf("DTSTART does not match RRULE clock")
	}
	p := &Plan{source: source, start: wall, zone: zone, rule: r}
	if r.count != 0 {
		p.bound = new(cutoff)
	}
	var buf [31]time.Time
	if r.clock != nil {
		base, mask := p.clockDays(p.clockIndex(wall.Unix()))
		if mask&(1<<((wall.Unix()-base)/daySeconds)) == 0 || (r.position != 0 && p.clockSeek(wall.Unix(), 0) != wall.Unix()) {
			return nil, fmt.Errorf("DTSTART does not match RRULE")
		}
	} else if !slices.Contains(p.bucket(p.index(wall), &buf), instant) {
		return nil, fmt.Errorf("DTSTART does not match RRULE")
	}

	for _, line := range lines {
		key, values, _ := strings.Cut(line, ":")
		prop, _, _ := strings.Cut(key, ";")
		if prop != "RDATE" && prop != "EXDATE" {
			continue
		}
		if key != prop+suffix {
			return nil, fmt.Errorf("%s timezone differs from DTSTART", prop)
		}
		for value := range strings.SplitSeq(values, ",") {
			w, err := parseWall(value, tzid == "")
			if err != nil {
				return nil, fmt.Errorf("%s: %w", prop, err)
			}
			t, ok := resolveWall(w, zone)
			if !ok {
				return nil, fmt.Errorf("%s in a gap", prop)
			}
			if prop == "EXDATE" {
				if p.exclude == nil {
					p.exclude = map[time.Time]bool{}
				}
				p.exclude[t] = true
			} else {
				p.extra = append(p.extra, t)
			}
		}
	}
	slices.SortFunc(p.extra, time.Time.Compare)
	p.extra = slices.Compact(p.extra)
	return p, nil
}
