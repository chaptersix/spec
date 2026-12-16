#![doc = include_str!("../README.md")]
mod coverage;
mod search;
pub use search::Search;
#[cfg(feature = "exclusion-bench")]
mod exclusion_bench;
mod gap;
pub use gap::GapPolicy;
mod parse;
pub mod recurrence;
mod wall;
#[cfg(test)]
mod work;
use base64::prelude::*;
use chrono::{DateTime, Datelike, NaiveDate, SecondsFormat, Timelike, Utc};
use parse::{Calendar, Rule, Spec};
use serde::Serialize;
use tz::{timezone::TransitionRule, TimeZone};
type Result<T> = std::result::Result<T, String>;

const WARNING_THRESHOLD: u64 = 86_400;
const CALENDAR_END: i64 = 4_133_980_800; // 2101-01-01T00:00:00Z

fn interval_next(t: i64, step: i64, phase: i64) -> i64 {
    t + step - (t - phase).rem_euclid(step)
}

pub fn timestamp(input: &str) -> Result<DateTime<Utc>> {
    let t = DateTime::parse_from_rfc3339(input)
        .map_err(|e| e.to_string())?
        .to_utc();
    if !(1..=9999).contains(&t.year()) || t.timestamp_subsec_nanos() >= 1_000_000_000 {
        return Err("invalid timestamp".into());
    }
    Ok(t)
}

fn at(t: i64) -> Result<DateTime<Utc>> {
    DateTime::from_timestamp(t, 0).ok_or_else(|| "timestamp out of range".into())
}

// Built-in IANA tables live in the binary. Only supplied TZif bytes need
// private storage, even if the customer gives them a familiar zone name.
enum Rules {
    Named(tz::TimeZoneRef<'static>),
    Custom(Box<TimeZone>),
}
impl Rules {
    fn as_ref(&self) -> tz::TimeZoneRef<'_> {
        match self {
            Self::Named(rules) => *rules,
            Self::Custom(rules) => rules.as_ref().as_ref(),
        }
    }
}
struct Zone {
    rules: Rules,
    offsets: Vec<i64>,
}
impl Zone {
    fn load(name: &str, raw: &str) -> Result<Self> {
        let rules = if raw.is_empty() {
            let name = if name.is_empty() { "UTC" } else { name };
            if !tzdb::TZ_NAMES.contains(&name) {
                return Err(format!("unknown timezone {name}"));
            }
            Rules::Named(tzdb::tz_by_name(name).ok_or("unknown timezone")?)
        } else {
            let data = BASE64_STANDARD.decode(raw).map_err(|e| e.to_string())?;
            Rules::Custom(Box::new(
                TimeZone::from_tz_data(&data).map_err(|e| e.to_string())?,
            ))
        };
        let mut offsets: Vec<_> = rules
            .as_ref()
            .local_time_types()
            .iter()
            .map(|v| i64::from(v.ut_offset()))
            .collect();
        match rules.as_ref().extra_rule() {
            Some(TransitionRule::Fixed(x)) => offsets.push(x.ut_offset().into()),
            Some(TransitionRule::Alternate(x)) => offsets.extend([
                i64::from(x.std().ut_offset()),
                i64::from(x.dst().ut_offset()),
            ]),
            None => {}
        }
        offsets.sort_unstable();
        offsets.dedup();
        Ok(Self { rules, offsets })
    }
    fn offset(&self, t: i64) -> Result<i64> {
        self.rules
            .as_ref()
            .find_local_time_type(t)
            .map(|x| x.ut_offset().into())
            .map_err(|e| e.to_string())
    }
}

const ALL_FIELDS: [u64; 6] = [
    (1 << 60) - 1,
    (1 << 60) - 1,
    (1 << 24) - 1,
    0xfffffffe,
    8190,
    127,
];

impl Calendar {
    // Validated masks only. Unix weeks start on Thursday (weekday four).
    fn weekly_phase(&self) -> Option<u32> {
        let [second, minute, hour, _, _, weekday] = self.masks;
        if self.years.is_some()
            || self.masks[3..5] != ALL_FIELDS[3..5]
            || ![second, minute, hour, weekday]
                .iter()
                .all(|m| m.is_power_of_two())
        {
            return None;
        }
        let days = (weekday.trailing_zeros() + 3) % 7;
        Some(
            ((days * 24 + hour.trailing_zeros()) * 60 + minute.trailing_zeros()) * 60
                + second.trailing_zeros(),
        )
    }

    fn matches(&self, local: DateTime<Utc>) -> bool {
        self.has(2, local.hour())
            && self.has(1, local.minute())
            && self.has(0, local.second())
            && self.date(local.date_naive())
    }

    fn date(&self, d: NaiveDate) -> bool {
        self.year(d.year())
            && self.has(4, d.month())
            && self.has(3, d.day())
            && self.has(5, d.weekday().num_days_from_sunday())
    }
    fn possible(&self) -> bool {
        (2000..=2100).any(|y| {
            self.year(y)
                && (1..=12).any(|m| {
                    self.has(4, m)
                        && (1..=31).any(|d| {
                            self.has(3, d)
                                && NaiveDate::from_ymd_opt(y, m, d)
                                    .is_some_and(|date| self.date(date))
                        })
                })
        })
    }
    // Independently enumerate candidate wall times at each possible offset.
    // Round-trip each candidate through the zone at its actual UTC instant.
    fn next(&self, cursor: i64, zone: &Zone, best: i64) -> Result<i64> {
        // Search explicit TZif periods in UTC order. The transition second
        // belongs to the new period. Keep offset enumeration for POSIX tails
        // and leap-aware data, where the table alone is insufficient.
        let rules = zone.rules.as_ref();
        let mut cursor = cursor;
        // Global offset extrema give a conservative UTC lower bound for the
        // next eligible wall year, including custom zones and folds at midnight.
        if self.years.is_some() {
            let earliest = at(cursor + 1 + zone.offsets[0])?.year();
            let Some(y) = (earliest.max(2000)..=2100).find(|&y| self.year(y)) else {
                return Ok(best);
            };
            let jan = NaiveDate::from_ymd_opt(y, 1, 1)
                .ok_or("invalid year")?
                .and_time(chrono::NaiveTime::MIN)
                .and_utc()
                .timestamp();
            cursor = cursor.max(jan - zone.offsets[zone.offsets.len() - 1] - 1);
        }
        if best <= cursor + 1 {
            return Ok(best);
        }
        if rules.leap_seconds().is_empty() {
            let transitions = rules.transitions();
            let i = transitions.partition_point(|tr| tr.unix_leap_time() <= cursor + 1);
            for tr in &transitions[i..] {
                let stop = best.min(tr.unix_leap_time());
                let result = self.search(
                    cursor,
                    Some(zone),
                    stop,
                    std::iter::once(zone.offset(cursor + 1)?),
                )?;
                if result < stop || stop == best {
                    return Ok(result);
                }
                cursor = stop - 1;
            }
        }
        // Beyond the explicit table a fold can invalidate the current
        // offset for months. Try every offset in the next UTC hour before
        // searching the rest. This window is a performance hint only.
        let current = zone.offset(cursor + 1)?;
        let offsets = || {
            std::iter::once(current).chain(zone.offsets.iter().copied().filter(|&o| o != current))
        };
        if zone.offsets.len() > 1 && best > cursor + 3601 {
            let stop = cursor + 3601;
            let near = self.search(cursor, Some(zone), stop, offsets())?;
            if near < stop {
                return Ok(near);
            }
            cursor = stop - 1;
        }
        self.search(cursor, Some(zone), best, offsets())
    }

    fn search(
        &self,
        cursor: i64,
        zone: Option<&Zone>,
        mut best: i64,
        offsets: impl Iterator<Item = i64>,
    ) -> Result<i64> {
        for off in offsets {
            if best == cursor + 1 {
                break;
            }
            let first = at(cursor + 1 + off)?;
            let mut date = first.date_naive();
            'days: while date.year() <= 2100 {
                if !self.year(date.year()) {
                    let Some(year) = (date.year().max(1999) + 1..=2100).find(|&y| self.year(y))
                    else {
                        break;
                    };
                    date = NaiveDate::from_ymd_opt(year, 1, 1).ok_or("invalid year")?;
                }
                let midnight = date.and_time(chrono::NaiveTime::MIN).and_utc().timestamp() - off;
                if midnight >= best {
                    break;
                }
                if self.date(date) {
                    let floor = (cursor + 1 - midnight).max(0) as u32;
                    for h in floor / 3600..24 {
                        if !self.has(2, h) {
                            continue;
                        }
                        for m in floor.saturating_sub(h * 3600) / 60..60 {
                            if !self.has(1, m) {
                                continue;
                            }
                            let base = h * 3600 + m * 60;
                            let mut seconds =
                                self.masks[0] & (u64::MAX << floor.saturating_sub(base));
                            while seconds != 0 {
                                let t = midnight + i64::from(base + seconds.trailing_zeros());
                                if t >= best {
                                    break 'days;
                                }
                                if let Some(z) = zone {
                                    if z.offset(t)? != off {
                                        seconds &= seconds - 1;
                                        continue;
                                    }
                                }
                                best = t;
                                break 'days;
                            }
                        }
                    }
                }
                date = date.succ_opt().ok_or("date overflow")?;
            }
        }
        Ok(best)
    }
}

/// Policy for a repeated calendar label. Intervals
/// and exclusion predicates are independent of this selection.
#[derive(Debug, Clone, Copy, Default, Eq, PartialEq)]
pub enum FoldPolicy {
    #[default]
    Both,
    Earlier,
    Later,
    Skip,
}

/// Native calendar policies. Defaults preserve the original admission rules.
#[derive(Clone, Copy, Default)]
pub struct CompileOptions {
    pub fold: FoldPolicy,
    pub gap: GapPolicy,
    /// Apply TZ and CRON_TZ to @every when resolving the schedule zone.
    pub portable_zones: bool,
}

pub struct Plan<'a> {
    weekly_utc: Option<u32>,
    #[cfg(feature = "exclusion-bench")]
    index: Option<Box<exclusion_bench::Index>>,
    dense_utc: bool,
    only_adjusted: bool,
    gap: GapPolicy,
    fold: FoldPolicy,
    source: &'a str,
    zone: Zone,
    include: Vec<Calendar>,
    exclude: Vec<Calendar>,
    full_days: Vec<Calendar>,
    intervals: Vec<(i64, i64)>,
    start: i64,
    end: i64,
    jitter: i64,
}

#[derive(Serialize, Debug)]
#[serde(rename_all = "PascalCase")]
pub struct Occurrence {
    pub nominal: String,
    pub next: String,
    pub compute_limit_warning: bool,
}

#[derive(Clone, Debug)]
pub enum CompileError {
    Invalid(String),
    NoMatch,
}
impl CompileError {
    pub fn code(&self) -> &'static str {
        match self {
            Self::Invalid(_) => "invalid_spec",
            Self::NoMatch => "no_match",
        }
    }
}
impl std::fmt::Display for CompileError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::Invalid(e) => f.write_str(e),
            Self::NoMatch => f.write_str("no matching occurrence"),
        }
    }
}
impl std::error::Error for CompileError {}
impl<'a> Plan<'a> {
    pub fn source(&self) -> &'a str {
        self.source
    }
    pub fn compile(source: &'a str) -> std::result::Result<Self, CompileError> {
        Self::compile_with_dst(source, FoldPolicy::Both, GapPolicy::Skip)
    }

    /// Resolve repeated and missing labels before merging calendar and interval
    /// instants. Exclusions are tested on the resulting local time.
    pub fn compile_with_dst(
        source: &'a str,
        fold: FoldPolicy,
        gap: GapPolicy,
    ) -> std::result::Result<Self, CompileError> {
        Self::compile_with_options(
            source,
            CompileOptions {
                fold,
                gap,
                ..Default::default()
            },
        )
    }

    pub fn compile_with_options(
        source: &'a str,
        options: CompileOptions,
    ) -> std::result::Result<Self, CompileError> {
        let CompileOptions {
            fold,
            gap,
            portable_zones,
        } = options;
        let mut plan = Self::parse(source, portable_zones).map_err(CompileError::Invalid)?;
        if (fold != FoldPolicy::Both || gap != GapPolicy::Skip)
            && matches!(plan.zone.rules, Rules::Custom(_))
        {
            return Err(CompileError::Invalid(
                "DST selection requires an IANA zone or UTC".into(),
            ));
        }
        plan.fold = fold;
        plan.gap = gap;
        if !plan.exclude.is_empty() {
            if plan
                .exclude
                .iter()
                .any(|e| e.years.is_none() && e.masks == ALL_FIELDS)
            {
                return Err(CompileError::NoMatch);
            }
            // A wildcard inclusion also fires before the first explicit year.
            let covered = |c: &Calendar| {
                plan.exclude.iter().any(|e| {
                    e.years
                        .is_none_or(|years| c.years.is_some_and(|y| y & !years == 0))
                        && c.masks
                            .iter()
                            .zip(e.masks)
                            .all(|(&field, mask)| field & !mask == 0)
                })
            };
            // A shifted inclusion can escape an exclusion with identical masks.
            if plan.intervals.is_empty() && plan.include.iter().all(covered) {
                if gap == GapPolicy::Skip || plan.zone.offsets.len() == 1 {
                    return Err(CompileError::NoMatch);
                }
                // Raw jitter lookahead must still see excluded literal instants.
                plan.only_adjusted = plan.jitter == 0;
            }
        }
        if let [calendar] = plan.include.as_slice() {
            if plan.intervals.is_empty() && plan.zone.offsets == [0] {
                plan.weekly_utc = calendar.weekly_phase();
            }
        }
        plan.dense_utc = plan.zone.offsets == [0]
            && !plan.full_days.is_empty()
            && (plan.intervals.iter().any(|&(step, _)| step == 1)
                || plan
                    .include
                    .iter()
                    .any(|c| c.years.is_none() && c.masks == ALL_FIELDS));
        Ok(plan)
    }
    fn parse(source: &'a str, portable: bool) -> Result<Self> {
        let s: Spec = serde_json::from_str(source).map_err(|e| e.to_string())?;
        let start = s.start_time.as_deref().map(timestamp).transpose()?;
        let end = s.end_time.as_deref().map(timestamp).transpose()?;
        if matches!((start,end),(Some(a),Some(b)) if a>b) {
            return Err("end before start".into());
        }
        let jitter = s
            .jitter
            .as_deref()
            .map(|d| parse::duration(d, false))
            .transpose()?
            .unwrap_or(0)
            / 1_000_000;
        let mut include = Vec::new();
        let mut exclude = Vec::new();
        let mut intervals = Vec::new();
        for (i, c) in s.structured_calendar.iter().enumerate() {
            include.push(
                c.compile()
                    .map_err(|e| format!("structuredCalendar[{i}]: {e}"))?,
            )
        }
        for (i, c) in s.calendar.iter().enumerate() {
            include.push(c.compile().map_err(|e| format!("calendar[{i}]: {e}"))?)
        }
        for (i, c) in s.exclude_structured_calendar.iter().enumerate() {
            exclude.push(
                c.compile()
                    .map_err(|e| format!("excludeStructuredCalendar[{i}]: {e}"))?,
            )
        }
        for (i, c) in s.exclude_calendar.iter().enumerate() {
            exclude.push(
                c.compile()
                    .map_err(|e| format!("excludeCalendar[{i}]: {e}"))?,
            )
        }
        for (i, x) in s.interval.iter().enumerate() {
            intervals.push(
                parse::interval(&x.interval, x.phase.as_deref(), false)
                    .map_err(|e| format!("interval[{i}]: {e}"))?,
            )
        }
        let mut name = s.timezone_name.as_str();
        let mut previous = None;
        for (i, cron) in s.cron_string.iter().enumerate() {
            let (z, rule) =
                parse::cron(cron, portable).map_err(|e| format!("cronString[{i}]: {e}"))?;
            if previous.is_some_and(|p| p != z)
                || !z.is_empty() && (!name.is_empty() && name != z || !s.timezone_data.is_empty())
            {
                return Err("conflicting timezones".into());
            }
            previous = Some(z);
            if !z.is_empty() {
                name = z;
            }
            match rule {
                Rule::Calendar(c) => include.push(c),
                Rule::Interval(iv) => intervals.push(iv),
            }
        }
        if include.is_empty() && intervals.is_empty() {
            return Err("no inclusion rule".into());
        }
        Ok(Self {
            source,
            fold: FoldPolicy::Both,
            weekly_utc: None,
            #[cfg(feature = "exclusion-bench")]
            index: None,
            dense_utc: false,
            only_adjusted: false,
            gap: GapPolicy::Skip,
            zone: Zone::load(name, &s.timezone_data)?,
            include,
            full_days: coverage::full_days(&exclude),
            exclude,
            intervals,
            start: start.map_or(0, |v| {
                v.timestamp() + i64::from(v.timestamp_subsec_nanos() != 0)
            }),
            end: end.map_or(i64::MAX, |v| v.timestamp()),
            jitter,
        })
    }

    /// Apply fold selection to all calendar inclusions before merging.
    pub fn compile_with_fold(
        source: &'a str,
        fold: FoldPolicy,
    ) -> std::result::Result<Self, CompileError> {
        Self::compile_with_dst(source, fold, GapPolicy::Skip)
    }

    fn calendar_next(&self, cal: &Calendar, cursor: i64, best: i64) -> Result<i64> {
        let literal = if self.only_adjusted {
            best
        } else {
            self.literal_next(cal, cursor, best)?
        };
        if self.gap == GapPolicy::Skip || self.zone.offsets.len() == 1 || literal <= cursor + 1 {
            return Ok(literal);
        }
        self.gap.adjusted_next(cal, &self.zone, cursor, literal)
    }

    fn literal_next(&self, cal: &Calendar, mut cursor: i64, best: i64) -> Result<i64> {
        loop {
            let t = cal.next(cursor, &self.zone, best)?;
            // A competing head can be an interval. Never apply the calendar
            // policy to that upper bound.
            if t >= best || self.fold == FoldPolicy::Both || self.zone.offsets.len() == 1 {
                return Ok(t);
            }
            let label = t + self.zone.offset(t)?;
            let (lo, hi) =
                wall::bounds(label, &self.zone)?.ok_or("candidate does not round trip")?;
            if lo == hi
                || (self.fold == FoldPolicy::Earlier && t == lo)
                || (self.fold == FoldPolicy::Later && t == hi)
            {
                return Ok(t);
            }
            cursor = t;
        }
    }

    // A dense UTC jump accounts for every rejected tick. For sparse
    // streams jump only after warning, when exact counts no longer matter.
    fn skip_proof(&self, proof: &Calendar, t: i64, local: DateTime<Utc>) -> Option<i64> {
        if proof.masks != ALL_FIELDS {
            return (self.dense_utc && proof.date(local.date_naive()))
                .then(|| (t - t.rem_euclid(86400) + 86399).min(self.end));
        }
        let year = local.year();
        if !proof.year(year) {
            return None;
        }
        // All possible offsets must keep the skipped instants in covered years.
        let jan = |y| {
            NaiveDate::from_ymd_opt(y, 1, 1)
                .unwrap()
                .and_time(chrono::NaiveTime::MIN)
                .and_utc()
                .timestamp()
        };
        if t + self.zone.offsets[0] < jan(year) {
            return None;
        }
        let mut end = year + 1;
        while end <= 2100 && proof.year(end) {
            end += 1;
        }
        Some(
            t.max(jan(end) - self.zone.offsets[self.zone.offsets.len() - 1] - 1)
                .min(self.end),
        )
    }

    #[inline]
    fn matching_exclusion(&self, local: DateTime<Utc>) -> Option<&Calendar> {
        #[cfg(feature = "exclusion-bench")]
        if let Some(index) = &self.index {
            return self.exclude.get(index.first(local));
        }
        self.exclude.iter().find(|c| c.matches(local))
    }

    fn candidate(&self, nominal: DateTime<Utc>, following: i64, skipped: u64) -> Candidate {
        let mut ms = self.jitter.min(u32::MAX as i64);
        if following != i64::MAX {
            ms = ms.min((following - nominal.timestamp()) * 1000);
        }
        Candidate {
            nominal,
            cap_ms: ms as u32,
            warning: skipped >= WARNING_THRESHOLD,
        }
    }

    fn raw(&self, t: i64, heads: &mut [i64]) -> Result<i64> {
        if let Some(phase) = self.weekly_utc {
            const WEEK: i64 = 7 * 86400;
            let next = interval_next(t, WEEK, i64::from(phase));
            return Ok(if next < CALENDAR_END { next } else { i64::MAX });
        }
        let mut best = i64::MAX;
        for &(d, p) in &self.intervals {
            best = best.min(interval_next(t, d, p))
        }
        if heads.is_empty() {
            for cal in &self.include {
                best = self.calendar_next(cal, t, best)?;
            }
        } else {
            // Each head must be exact. Using the running minimum as its
            // bound would cache another calendar's timestamp as this one's.
            for (cal, head) in self.include.iter().zip(heads.iter_mut()) {
                if *head <= t {
                    *head = self.calendar_next(cal, t, i64::MAX)?;
                }
                best = best.min(*head);
            }
        }
        Ok(best)
    }

    /// Check that the plan has a witness after the exclusive cursor.
    pub fn verify_after(
        &self,
        after: DateTime<Utc>,
    ) -> std::result::Result<Occurrence, CompileError> {
        self.occurrences(after, "")
            .next()
            .ok_or(CompileError::NoMatch)?
            .map(Occurrence::from)
    }

    /// Iterate after the exclusive cursor without formatting timestamps.
    /// An empty schedule yields one NoMatch error. Normal exhaustion after
    /// at least one result yields None. All errors terminate the iterator.
    ///
    /// ```
    /// use temporal_schedule_spec::{timestamp, Plan};
    /// let plan = Plan::compile(r#"{"cronString":["@every 1m"]}"#).unwrap();
    /// let after = timestamp("2026-01-01T00:00:00Z").unwrap();
    /// let first = plan.occurrences(after, "").next().unwrap().unwrap();
    /// assert_eq!(first.next.timestamp_millis(), after.timestamp_millis() + 60_000);
    /// ```
    pub fn occurrences<'p>(&'p self, after: DateTime<Utc>, seed: &'p str) -> Occurrences<'p> {
        Occurrences {
            plan: self,
            seed,
            cursor: after.timestamp().max(self.start - 1),
            hash: Vec::new(),
            heads: Vec::new(),
            state: State::Fresh,
        }
    }

    /// Return an error on an empty first page. A shorter nonempty page is valid.
    pub fn preview(
        &self,
        after: DateTime<Utc>,
        seed: &str,
        count: usize,
    ) -> std::result::Result<Vec<Occurrence>, CompileError> {
        if count == 0 {
            return Err(CompileError::Invalid("count must be positive".into()));
        }
        // Reserve normal preview pages without reserving an unchecked caller count.
        let mut out = Vec::with_capacity(count.min(100));
        let mut iter = self.occurrences(after, seed);
        if count > 1 {
            iter.cache_heads();
        }
        for item in iter.take(count) {
            out.push(item?.into());
        }
        Ok(out)
    }
}

/// UTC instants before and after jitter, with no timestamp strings.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct NumericOccurrence {
    pub nominal: DateTime<Utc>,
    pub next: DateTime<Utc>,
    pub compute_limit_warning: bool,
}

impl From<NumericOccurrence> for Occurrence {
    fn from(value: NumericOccurrence) -> Self {
        Self {
            nominal: value.nominal.to_rfc3339_opts(SecondsFormat::AutoSi, true),
            next: format_instant(value.next),
            compute_limit_warning: value.compute_limit_warning,
        }
    }
}

enum State {
    Fresh,
    Running,
    Done,
}

/// Each iterator owns its cursor and scratch buffers, leaving the plan immutable.
pub struct Occurrences<'p> {
    plan: &'p Plan<'p>,
    seed: &'p str,
    cursor: i64,
    hash: Vec<u8>,
    heads: Vec<i64>,
    state: State,
}

impl Iterator for Occurrences<'_> {
    type Item = std::result::Result<NumericOccurrence, CompileError>;

    fn next(&mut self) -> Option<Self::Item> {
        match self.state {
            State::Done => return None,
            State::Running => self.cache_heads(),
            State::Fresh => {}
        }
        match self.advance() {
            Ok(Some(item)) => {
                self.state = State::Running;
                Some(Ok(item))
            }
            Ok(None) => {
                let empty = matches!(self.state, State::Fresh);
                self.state = State::Done;
                empty.then_some(Err(CompileError::NoMatch))
            }
            Err(e) => {
                self.state = State::Done;
                Some(Err(CompileError::Invalid(e)))
            }
        }
    }
}
impl std::iter::FusedIterator for Occurrences<'_> {}

impl Occurrences<'_> {
    // A single lookup needs only the earliest result. Cache exact calendar
    // candidates once a second result is requested or known to be needed.
    fn cache_heads(&mut self) {
        if self.plan.include.len() > 1 && self.heads.is_empty() {
            self.heads.resize(self.plan.include.len(), i64::MIN);
        }
    }

    fn advance(&mut self) -> Result<Option<NumericOccurrence>> {
        Ok(self
            .candidate()?
            .map(|item| item.resolve(self.seed, &mut self.hash)))
    }

    fn candidate(&mut self) -> Result<Option<Candidate>> {
        let plan = self.plan;
        let mut skipped = 0u64;
        loop {
            let t = plan.raw(self.cursor, &mut self.heads)?;
            if t == i64::MAX || t > plan.end {
                return Ok(None);
            }
            let nominal = at(t)?;
            if nominal.year() > 2100 {
                return Ok(None);
            }
            self.cursor = t;
            if !plan.exclude.is_empty() {
                let local = at(t + plan.zone.offset(t)?)?;
                if plan.matching_exclusion(local).is_some() {
                    #[cfg(test)]
                    crate::work::REJECTED.with(|c| c.set(c.get() + 1));
                    skipped += 1;
                    if plan.dense_utc || skipped >= WARNING_THRESHOLD {
                        if let Some(last) = plan
                            .full_days
                            .iter()
                            .find_map(|proof| plan.skip_proof(proof, t, local))
                        {
                            self.cursor = last;
                            if plan.dense_utc {
                                skipped += (last - t) as u64;
                            }
                        }
                    }
                    continue;
                }
            }
            let following = if plan.jitter > 0 {
                plan.raw(t, &mut self.heads)?
            } else {
                i64::MAX
            };
            return Ok(Some(plan.candidate(nominal, following, skipped)));
        }
    }
}

/// Seed-independent result of one seek, including the raw jitter bound.
#[derive(Clone, Copy)]
struct Candidate {
    nominal: DateTime<Utc>,
    cap_ms: u32,
    warning: bool,
}

impl Candidate {
    fn resolve(self, seed: &str, hash: &mut Vec<u8>) -> NumericOccurrence {
        let t = self.nominal.timestamp();
        let mut ms = i64::from(self.cap_ms);
        if ms > 0 {
            // Go UTC Time.MarshalBinary v1 uses seconds from year 1 and offset -1.
            if hash.is_empty() {
                hash.reserve(15 + seed.len());
                hash.push(1);
                hash.extend([0u8; 12]);
                hash.extend([255, 255]);
                hash.extend(seed.as_bytes());
            }
            hash[1..9].copy_from_slice(&(t + 62135596800i64).to_be_bytes());
            ms = ((u64::from(farmhash::fingerprint32(hash)) * ms as u64) >> 32) as i64;
        }
        NumericOccurrence {
            nominal: self.nominal,
            next: self.nominal + chrono::Duration::milliseconds(ms),
            compute_limit_warning: self.warning,
        }
    }
}

mod seek_cache;
pub use seek_cache::SeekCache;

/// Compatibility path for users of the original fleet feature.
pub mod fleet {
    pub use crate::SeekCache as Cache;
}

// Match Go's RFC3339Nano formatting, including trimmed fractional zeros.
fn format_instant(t: DateTime<Utc>) -> String {
    let mut text = t.to_rfc3339_opts(SecondsFormat::AutoSi, true);
    if text.contains('.') {
        text.pop();
        while text.ends_with('0') {
            text.pop();
        }
        text.push('Z');
    }
    text
}

#[cfg(test)]
mod weekly_tests {
    use super::*;
    #[test]
    fn compare_general_search() {
        for source in [
            r#"{"cronString":["0 0 * * MON,FRI"]}"#,
            r#"{"cronString":["0 0 1 * MON"]}"#,
            r#"{"cronString":["0 0 * FEB MON"]}"#,
            r#"{"cronString":["0 0 0 * * 1 2026"]}"#,
            r#"{"cronString":["0 0 * * MON"],"timezoneName":"America/New_York"}"#,
            r#"{"cronString":["0 0 * * MON","@every 1h"]}"#,
        ] {
            assert_eq!(Plan::compile(source).unwrap().weekly_utc, None, "{source}");
        }
        for day in 0..7 {
            let source = format!(
                r#"{{"cronString":["59 32 1 * * {day} *"],"excludeCalendar":[{{"dayOfMonth":"1"}}],"jitter":"800000s"}}"#
            );
            let fast = Plan::compile(&source).unwrap();
            assert!(fast.weekly_utc.is_some());
            let mut general = Plan::compile(&source).unwrap();
            general.weekly_utc = None;
            for year in [1969, 2026, 2100, 2101] {
                let after = timestamp(&format!("{year}-12-17T00:00:00.001Z")).unwrap();
                let read = |p: &Plan<'_>| {
                    p.occurrences(after, "owner")
                        .take(5)
                        .map(|r| match r {
                            Ok(v) => Some(v),
                            Err(CompileError::NoMatch) => None,
                            Err(e) => panic!("{e:?}"),
                        })
                        .collect::<Vec<_>>()
                };
                assert_eq!(read(&fast), read(&general));
            }
        }
    }
}
