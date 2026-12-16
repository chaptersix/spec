package scheduler

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/chaptersix/spec/internal/work"

	"github.com/dgryski/go-farm"
	schedulepb "go.temporal.io/api/schedule/v1"
	"google.golang.org/protobuf/proto"
)

const DefaultWarnIterations = 24 * 60 * 60

type (
	CompiledSpec struct {
		weeklyUTC      int32 // Unix week phase plus one, zero selects general search
		denseUTC       bool
		portableZones  bool
		fullyExcluded  bool
		blocks         []exclusionBlock
		spec           *schedulepb.ScheduleSpec
		tz             *time.Location
		intervals      []compiledInterval
		calendar       []*compiledCalendar
		excludes       []*compiledCalendar
		fullDays       []*compiledCalendar
		warnIterations func() int
		maxIterations  func() int
	}

	GetNextTimeResult struct {
		Nominal time.Time // scheduled time before adding jitter
		Next    time.Time // scheduled time after adding jitter
		// ComputeLimitWarning is set when the search crossed the (non-fatal) warn threshold
		// before returning. It carries no scheduling meaning; callers surface it as a metric +
		// log so an over-excluded spec is observable without stopping the schedule.
		ComputeLimitWarning bool
	}

	SpecBuilder struct {
		portableZones  bool
		zones          *zoneCache
		warnIterations func() int
		maxIterations  func() int
	}
)

// ErrComputeLimitExceeded is returned by GetNextTime when the search for the next matching time
// hits the hard compute iteration bound before finding a non-excluded time.
var ErrComputeLimitExceeded = errors.New("schedule spec next-time search exceeded the compute iteration limit")
var ErrScheduleSpecLimitHit = errors.New("the schedule calendar specification has too many exclusions. Please modify the specification.")

// NewSpecBuilder accepts callbacks for warning and iteration limits.
func NewSpecBuilder(warnIterations, maxIterations func() int) *SpecBuilder {
	return &SpecBuilder{zones: &zoneCache{}, warnIterations: warnIterations, maxIterations: maxIterations}
}

// Compile borrows an immutable input. Callers must not mutate it while the
// plan is in use. Only CanonicalForm and DuplicatesRemoved request normalization.
func Compile(spec *schedulepb.ScheduleSpec) (*CompiledSpec, error) {
	return CompileWithDST(spec, FoldBoth, GapSkip)
}

func compileBorrowed(spec *schedulepb.ScheduleSpec, portable bool) (*CompiledSpec, error) {
	// One-shot callers have no builder to reuse. Avoid a throwaway cache.
	b := SpecBuilder{portableZones: portable, warnIterations: func() int { return 0 }, maxIterations: func() int { return 0 }}
	return b.NewCompiledSpec(spec)
}

func (b *SpecBuilder) NewCompiledSpec(spec *schedulepb.ScheduleSpec) (*CompiledSpec, error) {
	return b.compileInput(spec)
}

// Original returns the original borrowed input. Treat it as read-only, just
// like the argument to Compile. Use CompileJSON for owned immutable text.
func (cs *CompiledSpec) Original() *schedulepb.ScheduleSpec { return cs.spec }

// CleanSpec sets default values in ranges.
func CleanSpec(spec *schedulepb.ScheduleSpec) {
	for _, structured := range spec.GetStructuredCalendar() {
		cleanCalendar(structured)
	}
	for _, structured := range spec.GetExcludeStructuredCalendar() {
		cleanCalendar(structured)
	}
}

func cleanCalendar(structured *schedulepb.StructuredCalendarSpec) {
	cleanRanges := func(ranges []*schedulepb.Range) {
		for _, r := range ranges {
			if r.End < r.Start {
				r.End = r.Start
			}
			if r.Step == 0 {
				r.Step = 1
			}
		}
	}
	cleanRanges(structured.Second)
	cleanRanges(structured.Minute)
	cleanRanges(structured.Hour)
	cleanRanges(structured.DayOfMonth)
	cleanRanges(structured.Month)
	cleanRanges(structured.Year)
	cleanRanges(structured.DayOfWeek)
}

//revive:disable-next-line:cognitive-complexity
func canonicalizeSpec(spec *schedulepb.ScheduleSpec) (canonical *schedulepb.ScheduleSpec, duplicatesRemoved int, err error) {
	return canonicalizeWithZones(spec, false)
}

func canonicalizeWithZones(spec *schedulepb.ScheduleSpec, portable bool) (*schedulepb.ScheduleSpec, int, error) {
	// make copy so we can change some fields
	spec = proto.CloneOf(spec)

	// parse CalendarSpecs to StructuredCalendarSpecs
	for _, cal := range spec.Calendar {
		structured, err := parseCalendarToStructured(cal)
		if err != nil {
			return nil, 0, err
		}
		spec.StructuredCalendar = append(spec.StructuredCalendar, structured)
	}
	spec.Calendar = nil

	// parse ExcludeCalendars
	for _, cal := range spec.ExcludeCalendar {
		structured, err := parseCalendarToStructured(cal)
		if err != nil {
			return nil, 0, err
		}
		spec.ExcludeStructuredCalendar = append(spec.ExcludeStructuredCalendar, structured)
	}
	spec.ExcludeCalendar = nil

	// parse CronStrings
	const unset = "__unset__"
	cronTZ := unset
	for _, cs := range spec.CronString {
		structured, interval, tz, err := parseCronWithZones(cs, portable)
		if err != nil {
			return nil, 0, err
		}
		if cronTZ != unset && tz != cronTZ {
			// all cron strings must agree on timezone (whether present or not)
			return nil, 0, errConflictingTimezoneNames
		}
		cronTZ = tz
		if structured != nil {
			spec.StructuredCalendar = append(spec.StructuredCalendar, structured)
		}
		if interval != nil {
			spec.Interval = append(spec.Interval, interval)
		}
	}
	spec.CronString = nil

	// if we have cron string(s), copy the timezone to spec, checking for conflict first.
	// if cron string timezone is empty string, don't copy, let the one in spec be used.
	if cronTZ != unset && cronTZ != "" {
		if spec.TimezoneName != "" && spec.TimezoneName != cronTZ || spec.TimezoneData != nil {
			return nil, 0, errConflictingTimezoneNames
		} else if spec.TimezoneName == "" {
			spec.TimezoneName = cronTZ
		}
	}

	// validate structured calendar
	for _, structured := range spec.StructuredCalendar {
		if err := ValidateStructuredCalendar(structured); err != nil {
			return nil, 0, err
		}
	}

	// validate intervals
	for _, interval := range spec.Interval {
		if err := validateInterval(interval); err != nil {
			return nil, 0, err
		}
	}

	var err error
	var removedCalendars, removedExcludes, removedIntervals int
	if spec.StructuredCalendar, removedCalendars, err = dedupeCalendars(spec.GetStructuredCalendar()); err != nil {
		return nil, 0, err
	}
	if spec.ExcludeStructuredCalendar, removedExcludes, err = dedupeCalendars(spec.GetExcludeStructuredCalendar()); err != nil {
		return nil, 0, err
	}
	if spec.Interval, removedIntervals, err = dedupeIntervals(spec.GetInterval()); err != nil {
		return nil, 0, err
	}

	return spec, removedCalendars + removedExcludes + removedIntervals, nil
}

// dedupeCalendars treats entries as duplicates when they match after range defaults are filled in.
func dedupeCalendars(cals []*schedulepb.StructuredCalendarSpec) ([]*schedulepb.StructuredCalendarSpec, int, error) {
	normalize := func(cal *schedulepb.StructuredCalendarSpec) proto.Message {
		cal = proto.CloneOf(cal)
		cleanCalendar(cal)
		return cal
	}
	return dedupe(cals, normalize)
}

func dedupeIntervals(intervals []*schedulepb.IntervalSpec) ([]*schedulepb.IntervalSpec, int, error) {
	identity := func(iv *schedulepb.IntervalSpec) proto.Message { return iv }
	return dedupe(intervals, identity)
}

// dedupe keeps the first of the items whose normalized forms are equal, in order.
func dedupe[T proto.Message](items []T, normalize func(T) proto.Message) ([]T, int, error) {
	if len(items) < 2 {
		return items, 0, nil
	}
	kept := make([]T, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		key, err := proto.MarshalOptions{Deterministic: true}.Marshal(normalize(item))
		if err != nil {
			return nil, 0, err
		}
		if _, ok := seen[string(key)]; ok {
			continue
		}
		seen[string(key)] = struct{}{}
		kept = append(kept, item)
	}
	return kept, len(items) - len(kept), nil
}

// ValidateStructuredCalendar checks that every range is within its field's bounds.
func ValidateStructuredCalendar(scs *schedulepb.StructuredCalendarSpec) error {
	if scs == nil {
		return errors.New("nil structured calendar")
	}
	var errs []string

	checkRanges := func(ranges []*schedulepb.Range, field string, minVal, maxVal int32) {
		for _, r := range ranges {
			if r == nil { // shouldn't happen
				errs = append(errs, "range is nil")
				continue
			}
			if r.Start < minVal || r.Start > maxVal {
				errs = append(errs, fmt.Sprintf("%s Start is not in range [%d-%d]", field, minVal, maxVal))
			}
			if r.End != 0 && (r.End < r.Start || r.End > maxVal) {
				errs = append(errs, fmt.Sprintf("%s End is before Start or not in range [%d-%d]", field, minVal, maxVal))
			}
			if r.Step < 0 {
				errs = append(errs, fmt.Sprintf("%s has invalid Step", field))
			}
		}
	}

	checkRanges(scs.Second, "Second", 0, 59)
	checkRanges(scs.Minute, "Minute", 0, 59)
	checkRanges(scs.Hour, "Hour", 0, 23)
	checkRanges(scs.DayOfMonth, "DayOfMonth", 1, 31)
	checkRanges(scs.Month, "Month", 1, 12)
	checkRanges(scs.Year, "Year", minCalendarYear, maxCalendarYear)
	checkRanges(scs.DayOfWeek, "DayOfWeek", 0, 6)

	if len(scs.Comment) > maxCommentLen {
		errs = append(errs, "comment is too long")
	}

	if len(errs) > 0 {
		return errors.New("invalid calendar spec: " + strings.Join(errs, ", "))
	}
	return nil
}

func validateInterval(i *schedulepb.IntervalSpec) error {
	if i == nil {
		return errors.New("interval is nil")
	}
	// TODO: use timestamp.ValidateAndCapProtoDuration after switching to state machine based implementation.
	// 	Not adding it to workflow based implementation to avoid potential non-determinism errors.
	iv, phase := i.Interval.AsDuration(), i.Phase.AsDuration()
	if iv < time.Second {
		return errors.New("interval is too small")
	} else if phase < 0 {
		return errors.New("phase is negative")
	} else if phase >= iv {
		return errors.New("phase cannot be greater than Interval")
	}
	return nil
}

func (b *SpecBuilder) loadTimezone(spec *schedulepb.ScheduleSpec) (*time.Location, error) {
	if spec.TimezoneData != nil {
		return time.LoadLocationFromTZData(spec.TimezoneName, spec.TimezoneData)
	}

	if b.zones == nil || spec.TimezoneName == "" || spec.TimezoneName == "UTC" || spec.TimezoneName == "Local" {
		return time.LoadLocation(spec.TimezoneName)
	}
	return b.zones.load(spec.TimezoneName, time.Now())
}

// CanonicalView is an explicit compatibility export. It never modifies the input.
func (cs *CompiledSpec) CanonicalView() (*schedulepb.ScheduleSpec, int, error) {
	return canonicalizeWithZones(cs.spec, cs.portableZones)
}

// CanonicalForm is retained for compatibility. Prefer Original for user-facing data.
func (cs *CompiledSpec) CanonicalForm() *schedulepb.ScheduleSpec {
	s, _, _ := cs.CanonicalView()
	return s
}

// DuplicatesRemoved returns the count the legacy exporter would remove.
func (cs *CompiledSpec) DuplicatesRemoved() int { _, n, _ := cs.CanonicalView(); return n }

// Returns the earliest time that matches the schedule spec that is after the given time.
// Returns: Nominal is the time that matches, pre-jitter. Next is the nominal time with
// jitter applied. If there is no matching time, Nominal and Next will be the zero time.
func (cs *CompiledSpec) GetNextTime(jitterSeed string, after time.Time) (GetNextTimeResult, error) {
	return cs.getNextTime(nil, jitterSeed, after, nil)
}

// GetNextTimeContext evaluates synchronously. Cancellation returns ctx.Err()
// with no occurrence, so the same cursor can be retried.
func (cs *CompiledSpec) GetNextTimeContext(ctx context.Context, seed string, after time.Time) (GetNextTimeResult, error) {
	return cs.lookupContext(ctx, seed, after, nil)
}

// Inner loops unwind with an empty candidate. Only this boundary exposes
// the result, after distinguishing cancellation from ordinary exhaustion.
func (cs *CompiledSpec) lookupContext(ctx context.Context, seed string, after time.Time, it *Iterator) (GetNextTimeResult, error) {
	if err := ctx.Err(); err != nil {
		return GetNextTimeResult{}, err
	}
	r, err := cs.getNextTime(contextStop(ctx), seed, after, it)
	if cause := ctx.Err(); cause != nil {
		return GetNextTimeResult{}, cause
	}
	return r, err
}

type searchStop func() bool

func (stop searchStop) canceled() bool { return stop != nil && stop() }

func contextStop(ctx context.Context) searchStop {
	done := ctx.Done()
	if done == nil {
		return nil
	}
	return func() bool {
		select {
		case <-done:
			return true
		default:
			return false
		}
	}
}

func (cs *CompiledSpec) getNextTime(stop searchStop, jitterSeed string, after time.Time, it *Iterator) (GetNextTimeResult, error) {
	candidate, err := cs.findCandidate(stop, after, it, cs.searchLimits())
	var scratch *[]byte
	if it != nil {
		scratch = &it.jitterBuf
	}
	return cs.resolveCandidate(candidate, jitterSeed, scratch), err
}

type searchLimits struct{ warn, max int }

func (cs *CompiledSpec) searchLimits() searchLimits {
	return searchLimits{warn: cs.warnIterations(), max: cs.maxIterations()}
}

// The nominal time and raw jitter bound are independent of the owner's seed.
type seekCandidate struct {
	nominal time.Time
	cap     time.Duration
	warning bool
}

func (cs *CompiledSpec) resolveCandidate(c seekCandidate, seed string, scratch *[]byte) GetNextTimeResult {
	result := GetNextTimeResult{Nominal: c.nominal, Next: c.nominal, ComputeLimitWarning: c.warning}
	if c.cap >= time.Millisecond {
		result.Next = cs.addJitter(seed, c.nominal, c.cap, scratch)
	}
	return result
}

func (cs *CompiledSpec) findCandidate(stop searchStop, after time.Time, it *Iterator, limits searchLimits) (seekCandidate, error) {
	// If we're starting before the schedule's allowed time range, jump up to right before
	// it. Subtract one nanosecond so fractional starts cannot admit a prior whole second.
	// note: AsTime returns unix epoch on nil StartTime
	if lower := cs.spec.StartTime.AsTime().Add(-time.Nanosecond); after.Before(lower) {
		after = lower
	}

	pastEndTime := func(t time.Time) bool {
		return cs.spec.EndTime != nil && t.After(cs.spec.EndTime.AsTime()) || t.Year() > maxCalendarYear
	}
	warnIterations := limits.warn
	if warnIterations <= 0 {
		warnIterations = DefaultWarnIterations
	}
	maxIterations := limits.max
	unlimited := maxIterations <= 0

	var warned bool
	var nominal time.Time
	for iterations := int64(0); nominal.IsZero() || cs.excludedDuring(stop, nominal); iterations++ {
		if stop.canceled() {
			return seekCandidate{}, nil
		}
		// Hard bound: stop an over-excluded / adversarial spec from spinning toward
		// maxCalendarYear. Disabled by default. An operator can
		// lower it to re-enable enforcement. Well-formed specs resolve in a handful of iterations.
		if work.Enabled && iterations > 0 {
			work.Rejected.Add(1)
		}
		// For a proven one-second stream the skipped population is exact,
		// including the boundary at which a configured limit would fire.
		if iterations > 0 && cs.denseUTC {
			last := cs.skipExcludedUTC(stop, after)
			iterations += last.Unix() - after.Unix()
			after = last
		}
		if !unlimited && iterations >= int64(maxIterations) {
			return seekCandidate{warning: true}, ErrComputeLimitExceeded
		}
		if iterations >= int64(warnIterations) {
			warned = true
			// A configured cap counts raw candidates, including rejected ones.
			if unlimited && !cs.denseUTC {
				after = cs.skipExcludedYear(stop, after)
			}
		}
		nominal = cs.raw(stop, after, it)
		after = nominal

		if nominal.IsZero() || pastEndTime(nominal) {
			return seekCandidate{warning: warned}, nil
		}
	}

	maxJitter := cs.spec.Jitter.AsDuration()
	if maxJitter < time.Millisecond {
		return seekCandidate{nominal: nominal, warning: warned}, nil
	}
	// Ensure that jitter doesn't push this time past the _next_ nominal start time
	if following := cs.raw(stop, nominal, it); !following.IsZero() {
		maxJitter = min(maxJitter, following.Sub(nominal))
	}
	return seekCandidate{nominal: nominal, cap: maxJitter, warning: warned}, nil
}

// Returns the next matching time (without jitter), or the zero value if no time matches.
func (cs *CompiledSpec) rawNextTime(after time.Time) (nominal time.Time) {
	return cs.raw(nil, after, nil)
}

// Each head is the earliest candidate strictly after the previous raw cursor.
// Refresh every consumed head, including ties. Jitter is bounded by the next
// raw candidate, so the next public cursor cannot skip that candidate.
func (cs *CompiledSpec) raw(stop searchStop, after time.Time, it *Iterator) time.Time {
	ts := after.Unix()
	if cs.weeklyUTC != 0 {
		next := (compiledInterval{every: 7 * 86400, phase: int64(cs.weeklyUTC - 1)}).next(ts)
		t := time.Unix(next, 0).UTC()
		// A nonexistent successor beyond the calendar horizon cannot cap jitter.
		if t.Year() > maxCalendarYear {
			return time.Time{}
		}
		return t
	}
	var minTimestamp int64 = math.MaxInt64
	var heads []int64
	reuse := it != nil && len(it.heads) > 0
	if reuse {
		heads = it.heads
	}
	for i := 0; i < len(cs.calendar)+len(cs.intervals); i++ {
		if stop.canceled() {
			return time.Time{}
		}
		var candidate int64
		if reuse && it.initialized && heads[i] > ts {
			candidate = heads[i]
		} else {
			if i < len(cs.calendar) {
				next := cs.calendar[i].nextDuring(stop, after)
				if next.IsZero() {
					candidate = math.MaxInt64
				} else {
					candidate = next.Unix()
				}
			} else {
				candidate = cs.intervals[i-len(cs.calendar)].next(ts)
			}
			if reuse {
				heads[i] = candidate
			}
		}
		minTimestamp = min(minTimestamp, candidate)
	}
	if reuse {
		it.initialized = true
	}
	if minTimestamp == math.MaxInt64 {
		return time.Time{}
	}
	return time.Unix(minTimestamp, 0).UTC()
}

// Returns the next matching time for a single interval spec.
type compiledInterval struct{ every, phase int64 }

func compileInterval(iv *schedulepb.IntervalSpec) compiledInterval {
	interval := max(int64(iv.Interval.AsDuration()/time.Second), 1)
	phase := max(int64(iv.Phase.AsDuration()/time.Second), 0)
	return compiledInterval{interval, phase}
}
func (iv compiledInterval) next(ts int64) int64 {
	interval, phase := iv.every, iv.phase
	// Round toward negative infinity for cursors before the first phase.
	q := (ts - phase) / interval
	if ts < phase && (ts-phase)%interval != 0 {
		q--
	}
	return (q+1)*interval + phase
}

// Returns true if any exclude spec matches the time.
func (cs *CompiledSpec) excluded(nominal time.Time) bool {
	return cs.excludedDuring(nil, nominal)
}

func (cs *CompiledSpec) excludedDuring(stop searchStop, nominal time.Time) bool {
	if cs.blocks != nil {
		return cs.indexedExclusion(stop, nominal)
	}
	for _, excal := range cs.excludes {
		if excal.matches(nominal) {
			return true
		}
	}
	return false
}

// Adds jitter to a nominal time, deterministically (by hashing the given time and a seed).
func (cs *CompiledSpec) addJitter(seed string, nominal time.Time, maxJitter time.Duration, scratch *[]byte) time.Time {
	if maxJitter < 0 {
		maxJitter = 0
	}

	// Each iterator or seek cache owns its buffer. FarmHash's assembly
	// declaration lets the input escape, so reuse the allocation across a batch.
	var buf []byte
	if scratch != nil {
		buf = *scratch
	}
	if cap(buf) < 16+len(seed) {
		buf = make([]byte, 0, 16+len(seed))
		if scratch != nil {
			*scratch = buf
		}
	}
	bin, err := nominal.AppendBinary(buf)
	if err != nil {
		return nominal
	}

	bin = append(bin, seed...)

	// we want to fit the result of a multiply in 64 bits, and use 32 bits of hash, which
	// leaves 32 bits for the range. if we use nanoseconds or microseconds, our range is
	// limited to only a few seconds or hours. using milliseconds supports up to 49 days.
	fp := uint64(farm.Fingerprint32(bin))
	ms := min(uint64(maxJitter.Milliseconds()), math.MaxUint32)
	jitter := time.Duration((fp*ms)>>32) * time.Millisecond
	return nominal.Add(jitter)
}
