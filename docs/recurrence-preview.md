# DST and RRULE preview

These experimental Go and Rust APIs live alongside the existing evaluator.
The default Temporal API continues to return both copies of repeated labels.

## Three examples to run

From the repository root run `make recurrence-build`. Both executables read
one JSON request per line and return a JSON array of UTC timestamps. The cursor
is exclusive and count is 1 through 100. The examples use no jitter.

```sh
cat > build/examples.jsonl <<'END'
{"spec":{"timezoneName":"America/New_York","cronString":["30 1 * * *"]},"fold":"later","after":"2026-11-01T05:00:00Z","count":1}
{"ical":"DTSTART;TZID=America/New_York:20260307T023000\nRRULE:FREQ=DAILY;COUNT=3","after":"2026-03-07T00:00:00Z","count":3}
{"ical":"DTSTART;TZID=America/New_York:20260430T090000\nRRULE:FREQ=MONTHLY;BYDAY=MO,TU,WE,TH,FR;BYSETPOS=-1;COUNT=3\nEXDATE;TZID=America/New_York:20260529T090000","after":"2026-04-01T00:00:00Z","count":3}
END
build/go-recurrence < build/examples.jsonl
build/rust-recurrence < build/examples.jsonl
```

Expected output for either engine with matching 2026 rules

```jsonl
["2026-11-01T06:30:00Z"]
["2026-03-07T07:30:00Z","2026-03-09T06:30:00Z","2026-03-10T06:30:00Z"]
["2026-04-30T13:00:00Z","2026-06-30T13:00:00Z"]
```

The first query selects New York’s second 01:30. The second skips March 8,
which has no 02:30, and still emits three results. The last selects the final
weekday of each month, then removes the May occurrence. It does not roll a
payment backward or spend an extra COUNT slot on July.

## Native fold and gap selection

Use Go `scheduler.CompileWithFold(spec, scheduler.FoldEarlier)` or Rust
`Plan::compile_with_fold(raw, FoldPolicy::Earlier)`. Retain the selected
policy alongside the input if caching plans. It is an explicit compiler
argument and cannot be recovered from the Temporal protobuf alone.

| Driver option | Go | Rust | Repeated label |
|---|---|---|---|
| both | FoldBoth | Both | All copies, existing default |
| earlier | FoldEarlier | Earlier | First UTC copy |
| later | FoldLater | Later | Last UTC copy |
| skip | FoldSkip | Skip | None |

Selection applies to all calendar inclusions in a plan. Absolute intervals still
contribute their own timestamps, even at a rejected copy. Exclusions retain their
literal clock matching. The policy is applied before source union and jitter
lookahead. Starting between two copies with earlier selected must skip the second
copy. Nondefault policies require a named IANA zone or UTC. Supply custom TZif
only with the existing both and skip defaults.

For gaps call Go `CompileWithDST(spec, FoldBoth, GapShiftForward)` or Rust
`Plan::compile_with_dst(raw, FoldPolicy::Both, GapPolicy::ShiftForward)`.
The optional driver field `gap` defaults to `skip`. Keep both policies in
the cache key. With a New York clock jumping from 01:59:59 to 03:00:00,
a requested 02:30 resolves as follows.

| gap | Go | Rust | Local result |
|---|---|---|---|
| skip | GapSkip | Skip | No occurrence |
| shift_forward | GapShiftForward | ShiftForward | 03:30 |
| shift_backward | GapShiftBackward | ShiftBackward | 01:30 |
| next_valid | GapNextValid | NextValid | 03:00 |

Shifts use the actual offset change, including half-hour and date-line jumps.
For a jump of width D at UTC instant T, forward results lie in [T,T+D)
and backward results in [T−D,T). Each engine searches the missing labels
at a constant offset in that window. The earliest adjusted and literal UTC
instants compete, so a shifted 02:45 can follow an ordinary 03:15. Equal
instants from any source fire once, including intervals. Apply the cursor,
start and end bounds to resolved instants. Match exclusions against the
resolved wall clock. Jitter uses the next raw distinct instant as its bound.

## Bounded iCalendar profile

In Go import `github.com/chaptersix/spec/recurrence`, call
`recurrence.Compile(fragment)`, then `plan.Preview(after, count)`. In Rust use
`temporal_schedule_spec::recurrence::Plan::compile(fragment)` and
`plan.preview(after, count)`. The numeric libraries return an empty page on
exhaustion. The drivers report `no_match` for an empty first page and
`invalid_spec` for unsupported or malformed input. The source accessor retains
the exact original text, including CRLF. Native and iCalendar requests are
separate. There is no implicit fallback to cron.

For a single successor, keep the compiled plan and call Go
`t, ok := plan.Next(after)` or Rust `let next = plan.next_after(after)?;`.
These return the first UTC instant strictly after the cursor. Go signals
exhaustion with a zero time and false. Rust returns `Ok(None)`. The scalar
paths use a stack slot and share the same evaluator as the page APIs.
Run either preview driver with `--single` to reproduce an RRULE page via
successive single-result calls. The JSON drivers still allocate for I/O.

- One matching DTSTART and one RRULE in either order. A maximum of 16 KiB of
  printable ASCII without spaces, line folding or blank lines. Use uppercase
  property and rule names, LF or CRLF separators and at most one final newline.
- Whole-second date-times in 2000–2100, inclusive. Use UTC with a trailing Z
  or local fields with a named TZID. Explicit gap timestamps fail validation.
  Ambiguous labels select the earlier UTC instant. Generated gaps and invalid
  month dates are skipped before positional selection and counting.
- SECONDLY, MINUTELY, HOURLY, DAILY, WEEKLY, MONTHLY or YEARLY with
  INTERVAL 1–9999. WEEKLY accepts WKST (default MO).
  COUNT 1–1,000,000 and inclusive UTC UNTIL are mutually exclusive. Ending
  before DTSTART is rejected. The civil year horizon can shorten a result.
- DAILY, WEEKLY, MONTHLY and YEARLY support distinct plain BYDAY values.
  MONTHLY and YEARLY also accept signed ordinal weekdays (±1–53).
  With YEARLY, an ordinal is relative to each selected month if BYMONTH
  is present and to the entire year otherwise. Plain and numbered weekdays
  form a union. A date selected more than once spends one COUNT slot.
  Ordinals refer to calendar dates before timezone resolution. BYSETPOS
  indexes the remaining candidates after gap removal.
  DAILY, MONTHLY and YEARLY accept BYMONTH (1–12) and BYMONTHDAY (±1–31).
  Negative days count back from month end. Duplicate selectors fail validation,
  while aliases such as 31 and −1 that resolve to one date count once.
  YEARLY with BYMONTHDAY alone searches every month. BYMONTH alone inherits
  the DTSTART day. Monthly filters intersect. A monthly rule with BYDAY,
  BYMONTHDAY or a clock selector can use one nonzero BYSETPOS from −31
  through 31 across all remaining times in the month.
  The initial DTSTART must match the rule. Count from that anchor even when
  seeking from a later date.
- RDATE and EXDATE accept repeated properties and comma-separated timestamps
  in the same timezone form as DTSTART. Take the union with RDATE, remove
  duplicates and subtract EXDATE after RRULE counting. Explicit inclusions
  can be outside the rule's UNTIL.
- Unsupported features include floating and date-only starts, embedded
  VTIMEZONE, overrides, multiple RRULEs, leap seconds, BYWEEKNO, BYYEARDAY,
  and date selectors on subdaily frequencies. See [RFC 5545](https://www.rfc-editor.org/rfc/rfc5545.html)
  sections 3.3.5, 3.3.10 and 3.8.5. This subset rejects some valid RFC inputs,
  including explicit gap values, instead of silently changing their meaning.

## Time selectors

Every frequency accepts BYHOUR (0–23), BYMINUTE (0–59) and BYSECOND
(0–59). Supply one or two unsigned digits per value. Duplicate numeric
values, including aliases such as 1 and 01, fail compilation. DTSTART
must match all explicit fields. A selector can filter the active interval
or add multiple times within it.

| Frequency | BYHOUR | BYMINUTE | BYSECOND |
|---|---|---|---|
| SECONDLY | Filter | Filter | Filter |
| MINUTELY | Filter | Filter | Expand |
| HOURLY | Filter | Expand | Expand |
| DAILY, WEEKLY, MONTHLY, YEARLY | Expand | Expand | Expand |

Omitted expanding fields inherit their value from DTSTART. Omitted
filters impose no restriction. Intervals stay anchored across midnight
and DST changes. For example, the following rule fires at 09:15, 09:45,
11:15 and 11:45 in New York. The hour containing DTSTART anchors the two-hour
step. The half-hour spacing within that hour comes from BYMINUTE.

```text
DTSTART;TZID=America/New_York:20260101T091500
RRULE:FREQ=HOURLY;INTERVAL=2;BYMINUTE=15,45;COUNT=4
```

For monthly BYSETPOS, discard missing timestamps before taking the
position. In New York, selecting the fourth Sunday timestamp from 02:30
and 03:30 each Sunday yields February 8 at 03:30, March 15 at 02:30 and
April 12 at 03:30. The March 8 gap removes only the 02:30 candidate.

```text
DTSTART;TZID=America/New_York:20260208T033000
RRULE:FREQ=MONTHLY;BYDAY=SU;BYHOUR=2,3;BYMINUTE=30;BYSETPOS=4;COUNT=3
```

## Civil steps and ordinal weekdays

For a New York start at 01:30 on March 8, 2026, the following hourly
rule returns 01:30, 03:30 and 04:30 local. The missing 02:30 consumes
no slot. During a fall transition only the first copy counts. This is
civil-time recurrence. A native interval always advances by elapsed time.

```text
DTSTART;TZID=America/New_York:20260308T013000
RRULE:FREQ=HOURLY;COUNT=3
```

To schedule 09:00 UTC on the final Friday of March and September,
use an anchor that matches the selector.

```text
DTSTART:20260327T090000Z
RRULE:FREQ=YEARLY;BYMONTH=3,9;BYDAY=-1FR
```

Omitting BYMONTH changes the rule to the final Friday of each year and
requires a December anchor. Both engines reject an inconsistent DTSTART.

## Verification and limits

Run `make recurrence-check` with Python 3.9+, python-dateutil and zoneinfo.
For reproducibility set ZONEINFO and PYTHONTZPATH to the same compiled tzdb
directory as Rust and ZONE_TAB to the corresponding zone1970.tab. The recorded
run used 2026f. [The checks](../checks/recurrence.py) use dateutil for UTC rules
and separate local round trips for DST, including seeks between fold copies.
The transition generator samples six-hour windows and checks selected labels.
[Fold.qnt](../models/Fold.qnt) compares UTC round trips to a finite gap and
fold oracle, including ties with intervals. It does not model RRULE parsing.

[Gap.qnt](../models/Gap.qnt) compares civil resolution with UTC search over
five ticks, two gap widths, four policies, interval phases, cursors and all
seven-label inclusion and exclusion masks. Apalache checked 3,145,728 initial
combinations at depth zero. This establishes the finite model property only.

[CountSeek.qnt](../models/CountSeek.qnt) compares the whole remaining set
against ten UTC ticks across a gap and a fold. Apalache checked 3,041,280
bounded combinations including cursor placement and EXDATE. Real timezone
data and ordinal rules are covered separately by [seek.py](../checks/seek.py).

[Clock.qnt](../models/Clock.qnt) checks 628,992 bounded inputs across
three frequency levels with two clock fields, interval alignment, a gap,
position, COUNT and an exclusive cursor. It does not cover parsing or
folds. [Clock checks](../checks/clock.py) use UTC dateutil expansions,
zoneinfo round trips, and independently enumerated interval phases.
Each RRULE vector runs against both the page and scalar APIs.

A counted plan determines the final RRULE occurrence lazily and caches the
boundary across queries. Fixed civil steps count grid points lost in positive
offset jumps. Go also selects weekly dates by rank within a repeating weekday
mask. Other calendar calculations count bits in month masks after accounting
for missing labels. No prior occurrence list is retained. A first seek near
exhaustion can still process months or transitions back to the anchor.
RDATE and EXDATE do not change the boundary.

Nondefault fold filtering can visit
many rejected labels in dense schedules. Measure those paths before enabling
them in production. These APIs provide local previews.

Time selectors use three masks. No day-sized array of seconds is needed.
For a single selected second with a 61-second interval, the aligned step
is the least common multiple of 60 and 61, or 3,660 seconds. Irregular
subdaily masks repeat after a whole number of civil days. A distant COUNT
lookup can skip complete cycles, account for missing labels in gaps and
search the remainder. A long partial cycle can still be expensive.

### Clock and scalar measurements

Run `make measure-recurrence`. The [results](../measurements/recurrence-clock.csv)
report three-run medians on a shared host. Each of 18 RRULE scenarios per
engine returned the expected instant and measured zero allocated bytes for
the scalar call on a reused plan. A one-element page generally allocated 24
bytes in Go and 12 in Rust. Compiling, formatting and transporting results
have separate costs. The allocation saving does not guarantee lower latency.

| Scenario | Go scalar | Rust scalar | Go compile + first page | Rust compile + first page |
|---|---:|---:|---:|---:|
| Ordinary daily | 1.54 µs | 0.97 µs | 40.65 µs | 1.96 µs |
| Daily with hour and minute lists | 2.38 µs | 1.09 µs | 21.88 µs | 2.68 µs |
| Same rule, spring gap | 3.42 µs | 1.18 µs | 25.58 µs | 2.85 µs |
| Monthly position | 6.41 µs | 1.25 µs | 40.39 µs | 4.15 µs |
| Every 61 seconds, second 0 | 0.20 µs | 0.18 µs | 3.58 µs | 2.20 µs |
| Every 61 seconds, seconds 0 and 17 | 0.29 µs | 0.33 µs | 999.16 µs | 200.23 µs |

The last two rows have different cursors. The first seeks from January 2099.
The second asks for the millionth occurrence in December 2057. The first
query for that irregular pattern pays to resolve the remaining partial cycle.
The raw CSV distinguishes `single` from `next` (a one-element page) and
`compile_and_next` (a fresh plan and a one-element page).

### Previous COUNT measurements

Run `make measure-recurrence` for three-run medians. The harness checks
each expected instant. The table compares the [previous implementation](../measurements/recurrence-before.csv)
and [COUNT optimization](../measurements/recurrence-after.csv) using the
same benchmark code. The baseline uses the version before ordinal support. All four cases start at 02:30 in New York on
January 1, 2026 and seek the final COUNT slot after January 2, 2099 at
00:00 UTC. First query includes compilation. Reuse measures one lookup
after warming the same plan. Times are microseconds.

| Rule | Go first before → after | Go reuse after | Rust first before → after | Rust reuse after |
|---|---:|---:|---:|---:|
| Daily | 16,386 → 172 | 1.54 | 8,574 → 32 | 1.06 |
| Weekly | 9,320 → 192 | 4.85 | 3,387 → 98 | 1.03 |
| Monthly | 1,825 → 285 | 4.48 | 1,874 → 68 | 1.14 |
| Yearly | 954 → 200 | 3.78 | 1,181 → 50 | 0.86 |

Reused single-result RRULE queries allocated 24 bytes in Go and 12 in Rust
(one allocation each). A counted daily compile allocated 5,552 bytes in Go
(up 40) and 312 bytes in Rust (unchanged). Rust stores its cache inline.
The ordinal case allocated another 112 bytes in each engine at compile time.
The millionth secondly occurrence took 1.07 µs in Go and 0.79 µs in Rust
on a reused plan. Allocation totals exclude stack storage and process RSS.
Timings include clock and loop overhead on a shared host. Small differences
need confirmation on a dedicated machine.
