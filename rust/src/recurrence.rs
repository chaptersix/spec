//! Experimental RFC 5545 recurrence fragments. The source is retained verbatim.
//! Unsupported properties and ambiguous floating-time inputs fail at admission.
use crate::{
    wall::{load_zone, resolve_wall},
    Zone,
};
use chrono::{DateTime, Datelike, NaiveDate, NaiveDateTime, Utc, Weekday};
use std::{collections::BTreeSet, sync::OnceLock};
mod calendar;
mod clock;
mod stride;

fn date_time(value: &str) -> Result<NaiveDateTime, String> {
    if value.len() != 15
        || !value.bytes().enumerate().all(|(i, b)| {
            if i == 8 {
                b == b'T'
            } else {
                b.is_ascii_digit()
            }
        })
    {
        return Err("expected YYYYMMDDTHHMMSS".into());
    }
    // Validated fixed-width digit groups contain at most four digits.
    let field = |range: std::ops::Range<usize>| {
        value[range]
            .bytes()
            .fold(0u32, |n, b| n * 10 + u32::from(b - b'0'))
    };
    let year = field(0..4) as i32;
    if !(2000..=2100).contains(&year) {
        return Err("year outside 2000..2100".into());
    }
    NaiveDate::from_ymd_opt(year, field(4..6), field(6..8))
        .and_then(|d| d.and_hms_opt(field(9..11), field(11..13), field(13..15)))
        .ok_or_else(|| "invalid date or clock time".into())
}

fn utc_date(value: &str) -> Result<DateTime<Utc>, String> {
    let local = value
        .strip_suffix('Z')
        .ok_or("UTC date-time must end in Z")?;
    Ok(date_time(local)?.and_utc())
}

fn weekday(value: &str) -> Result<Weekday, String> {
    match value {
        "MO" => Ok(Weekday::Mon),
        "TU" => Ok(Weekday::Tue),
        "WE" => Ok(Weekday::Wed),
        "TH" => Ok(Weekday::Thu),
        "FR" => Ok(Weekday::Fri),
        "SA" => Ok(Weekday::Sat),
        "SU" => Ok(Weekday::Sun),
        _ => Err(format!("invalid weekday {value}")),
    }
}

#[derive(PartialEq, Eq)]
enum Frequency {
    Fixed(i64),
    Weekly,
    Monthly,
    Yearly,
}

struct Rule {
    freq: Frequency,
    interval: u32,
    count: Option<u32>,
    until: Option<DateTime<Utc>>,
    weekdays: u8,
    // For each weekday, bit n-1 selects its nth occurrence from either end.
    ordinals: Option<Box<[[u64; 2]; 7]>>,
    week_start: Weekday,
    months: u32,
    month_days: u32,
    from_end: u32,
    position: Option<i32>,
    clock: Option<Box<clock::Clock>>,
}

fn positive(value: &str, max: u32) -> Result<u32, String> {
    if value.len() > 9 || !value.bytes().all(|b| b.is_ascii_digit()) {
        return Err("expected ASCII decimal digits".into());
    }
    value
        .parse::<u32>()
        .ok()
        .filter(|v| (1..=max).contains(v))
        .ok_or_else(|| format!("expected 1..{max}"))
}

// Bit n denotes the one-based month or day number n.
fn add_selector(mask: &mut u32, digits: &str, max: u32) -> Result<(), String> {
    if digits.len() > 2 {
        return Err("expected one or two digits".into());
    }
    let bit = 1 << positive(digits, max)?;
    if *mask & bit != 0 {
        return Err("duplicate numeric selector".into());
    }
    *mask |= bit;
    Ok(())
}

impl Rule {
    fn parse(value: &str) -> Result<Self, String> {
        let mut seen = BTreeSet::new();
        let mut freq = None;
        let mut interval = 1;
        let mut count = None;
        let mut until = None;
        let mut weekdays = 0;
        let mut ordinals = None;
        let mut week_start = None;
        let mut months = 0;
        let mut month_days = 0;
        let mut from_end = 0;
        let mut position = None;
        let mut clock = clock::Clock::default();
        for part in value.split(';') {
            let (key, val) = part.split_once('=').ok_or("expected RRULE key=value")?;
            if !seen.insert(key) {
                return Err(format!("duplicate RRULE {key}"));
            }
            match key {
                "FREQ" => {
                    freq = Some(match val {
                        "SECONDLY" => Frequency::Fixed(1),
                        "MINUTELY" => Frequency::Fixed(60),
                        "HOURLY" => Frequency::Fixed(3600),
                        "DAILY" => Frequency::Fixed(86400),
                        "WEEKLY" => Frequency::Weekly,
                        "MONTHLY" => Frequency::Monthly,
                        "YEARLY" => Frequency::Yearly,
                        _ => return Err("unsupported FREQ".into()),
                    })
                }
                "INTERVAL" => interval = positive(val, 9999)?,
                "COUNT" => count = Some(positive(val, 1_000_000)?),
                "UNTIL" => until = Some(utc_date(val)?),
                "BYHOUR" => clock.hours = clock::parse(val, 24)?,
                "BYMINUTE" => clock.minutes = clock::parse(val, 60)?,
                "BYSECOND" => clock.seconds = clock::parse(val, 60)?,
                "WKST" => week_start = Some(weekday(val)?),
                "BYMONTH" => {
                    for month in val.split(',') {
                        add_selector(&mut months, month, 12)?;
                    }
                }
                "BYMONTHDAY" => {
                    for day in val.split(',') {
                        if let Some(digits) = day.strip_prefix('-') {
                            add_selector(&mut from_end, digits, 31)?;
                        } else {
                            add_selector(
                                &mut month_days,
                                day.strip_prefix('+').unwrap_or(day),
                                31,
                            )?;
                        }
                    }
                }
                "BYDAY" => {
                    for day in val.split(',') {
                        // All input was checked to be ASCII at admission.
                        let (prefix, name) = day.split_at(day.len().saturating_sub(2));
                        let index = weekday(name)?.num_days_from_monday() as usize;
                        if prefix.is_empty() {
                            let bit = 1 << index;
                            if weekdays & bit != 0 {
                                return Err("duplicate BYDAY value".into());
                            }
                            weekdays |= bit;
                        } else {
                            let digits = prefix.strip_prefix(['+', '-']).unwrap_or(prefix);
                            if digits.len() > 2 {
                                return Err("expected one or two BYDAY digits".into());
                            }
                            let bit = 1u64 << (positive(digits, 53)? - 1);
                            let masks = ordinals.get_or_insert_with(|| Box::new([[0u64; 2]; 7]));
                            let mask = &mut masks[index][usize::from(prefix.starts_with('-'))];
                            if *mask & bit != 0 {
                                return Err("duplicate ordinal BYDAY".into());
                            }
                            *mask |= bit;
                        }
                    }
                }
                "BYSETPOS" => {
                    let n = positive(val.strip_prefix('-').unwrap_or(val), 31)? as i32;
                    position = Some(if val.starts_with('-') { -n } else { n });
                }
                _ => return Err(format!("unsupported RRULE part {key}")),
            }
        }
        let freq = freq.ok_or("missing FREQ")?;
        if count.is_some() && until.is_some() {
            return Err("COUNT and UNTIL are mutually exclusive".into());
        }
        if weekdays != 0
            && !matches!(
                freq,
                Frequency::Fixed(86400)
                    | Frequency::Weekly
                    | Frequency::Monthly
                    | Frequency::Yearly
            )
        {
            return Err("BYDAY requires DAILY, WEEKLY, MONTHLY or YEARLY".into());
        }
        if ordinals.is_some() && !matches!(freq, Frequency::Monthly | Frequency::Yearly) {
            return Err("ordinal BYDAY requires MONTHLY or YEARLY".into());
        }
        if week_start.is_some() && freq != Frequency::Weekly {
            return Err("WKST requires WEEKLY".into());
        }
        let has_days = month_days != 0 || from_end != 0;
        if (months != 0 || has_days)
            && !matches!(
                freq,
                Frequency::Fixed(86400) | Frequency::Monthly | Frequency::Yearly
            )
        {
            return Err("BYMONTH and BYMONTHDAY require DAILY, MONTHLY or YEARLY".into());
        }
        let has_clock = clock.hours | clock.minutes | clock.seconds != 0;
        let filtered_daily =
            freq == Frequency::Fixed(86400) && (months != 0 || has_days || weekdays != 0);
        if position.is_some()
            && ((weekdays == 0 && ordinals.is_none() && !has_days && !has_clock)
                || freq != Frequency::Monthly)
        {
            return Err("BYSETPOS requires MONTHLY and a day or clock selector".into());
        }
        Ok(Self {
            freq,
            interval,
            count,
            until,
            weekdays,
            ordinals,
            week_start: week_start.unwrap_or(Weekday::Mon),
            months,
            month_days,
            from_end,
            position,
            clock: (has_clock || filtered_daily).then(|| Box::new(clock)),
        })
    }

    fn matches_weekday(&self, date: NaiveDate) -> bool {
        let index = date.weekday().num_days_from_monday() as usize;
        if self.weekdays & (1 << index) != 0 {
            return true;
        }
        let Some(ordinals) = &self.ordinals else {
            return false;
        };
        let (day, length) = if self.freq == Frequency::Yearly && self.months == 0 {
            (date.ordinal0(), if date.leap_year() { 366 } else { 365 })
        } else {
            (date.day0(), u32::from(date.num_days_in_month()))
        };
        let [forward, reverse] = ordinals[index];
        forward & (1 << (day / 7)) != 0 || reverse & (1 << ((length - day - 1) / 7)) != 0
    }

    fn matches_day(&self, start: NaiveDate, date: NaiveDate) -> bool {
        let by_day = self.weekdays != 0 || self.ordinals.is_some();
        if by_day && !self.matches_weekday(date) {
            return false;
        }
        if self.month_days == 0 && self.from_end == 0 {
            return by_day || date.day() == start.day();
        }
        // Resolve both signs against one civil date so aliases like 31,-1
        // contribute only once to COUNT and BYSETPOS.
        self.month_days & (1 << date.day()) != 0
            || (self.from_end != 0
                && self.from_end & (1 << (u32::from(date.num_days_in_month()) - date.day0())) != 0)
    }

    // Count periods from DTSTART, including the partial first week under WKST.
    fn period(&self, start: NaiveDate, date: NaiveDate) -> u32 {
        let days = (date - start).num_days() as u32;
        match self.freq {
            Frequency::Fixed(_) => unreachable!("civil strides use stride_page"),
            Frequency::Weekly => (days + start.weekday().days_since(self.week_start)) / 7,
            Frequency::Monthly => {
                (date.year() - start.year()) as u32 * 12 + date.month() - start.month()
            }
            Frequency::Yearly => (date.year() - start.year()) as u32,
        }
    }
}

/// One validated recurrence with a borrowed iCalendar source.
pub struct Plan<'a> {
    source: &'a str,
    start: NaiveDateTime,
    zone: Zone,
    rule: Rule,
    extra: BTreeSet<DateTime<Utc>>,
    excluded: BTreeSet<DateTime<Utc>>,
    terminal: OnceLock<Result<Option<DateTime<Utc>>, String>>,
}

fn explicit(
    value: &str,
    named: bool,
    zone: &Zone,
) -> Result<(NaiveDateTime, DateTime<Utc>), String> {
    if !named {
        let t = utc_date(value)?;
        return Ok((t.naive_utc(), t));
    }
    let wall = date_time(value)?;
    let t = resolve_wall(wall, zone)?.ok_or("explicit local time is in a gap")?;
    Ok((wall, t))
}

// Borrow either the caller's one stack slot or a preview vector. Keep
// the earliest distinct instants, including RDATEs later than the cursor.
struct Page<'a> {
    slots: &'a mut [DateTime<Utc>],
    used: usize,
}

impl Page<'_> {
    fn insert(&mut self, t: DateTime<Utc>) -> bool {
        let cap = self.slots.len();
        if let Err(i) = self.slots[..self.used].binary_search(&t) {
            if i < cap {
                self.used = (self.used + 1).min(cap);
                self.slots.copy_within(i..self.used - 1, i + 1);
                self.slots[i] = t;
            }
        }
        self.used == cap && t >= self.slots[cap - 1]
    }
}

impl<'a> Plan<'a> {
    /// Parse one DTSTART and one RRULE, with optional matching RDATE and EXDATE lines.
    pub fn compile(source: &'a str) -> Result<Self, String> {
        if source.len() > 16384
            || source
                .bytes()
                .any(|b| !matches!(b, b'!'..=b'~' | b'\r' | b'\n'))
            || source.split('\r').skip(1).any(|s| !s.starts_with('\n'))
        {
            return Err("expected ASCII recurrence of at most 16 KiB with LF or CRLF".into());
        }
        let mut start = None;
        let mut rule = None;
        let mut dates = Vec::new();
        for line in source.lines() {
            let (head, value) = line.split_once(':').ok_or("expected property:value")?;
            let (key, param) = head
                .split_once(';')
                .map_or((head, None), |(k, p)| (k, Some(p)));
            match key {
                "DTSTART" if start.is_none() => start = Some((param, value)),
                "RRULE" if rule.is_none() && param.is_none() => rule = Some(Rule::parse(value)?),
                "RDATE" | "EXDATE" => dates.push((key, param, value)),
                _ => return Err(format!("unknown, duplicate or unsupported property {head}")),
            }
        }
        let (param, value) = start.ok_or("missing DTSTART")?;
        let name = match param {
            None => "UTC",
            Some(p) => p
                .strip_prefix("TZID=")
                .filter(|s| !s.is_empty())
                .ok_or("expected TZID")?,
        };
        let zone = load_zone(name)?;
        let (start, anchor) = explicit(value, param.is_some(), &zone)?;
        let mut plan = Self {
            source,
            start,
            zone,
            rule: rule.ok_or("missing RRULE")?,
            extra: BTreeSet::new(),
            excluded: BTreeSet::new(),
            terminal: OnceLock::new(),
        };
        if let Some(clock) = &mut plan.rule.clock {
            clock.bind(start, &plan.rule.freq, plan.rule.interval)?;
        }
        let matches = match &plan.rule.clock {
            Some(clock) => plan.clock_matches(clock)?,
            None => plan.candidate(start.date())? == Some(anchor),
        };
        if !matches {
            return Err("DTSTART must match RRULE".into());
        }
        if plan.rule.until.is_some_and(|end| end < anchor) {
            return Err("UNTIL before DTSTART".into());
        }
        for (key, p, values) in dates {
            if p != param {
                return Err(format!("{key} must match DTSTART timezone form"));
            }
            for value in values.split(',') {
                let (_, instant) = explicit(value, param.is_some(), &plan.zone)?;
                if key == "RDATE" {
                    plan.extra.insert(instant);
                } else {
                    plan.excluded.insert(instant);
                }
            }
        }
        Ok(plan)
    }

    pub fn source(&self) -> &'a str {
        self.source
    }

    // Pick a monthly position from *resolved* instances. A gap must not
    // displace a valid day. Apply DTSTART, cursor and exclusions only later.
    fn positioned(&self, date: NaiveDate, n: i32) -> Result<Option<DateTime<Utc>>, String> {
        let mut left = n.unsigned_abs();
        for i in 1..=31 {
            let day = if n < 0 { 32 - i } else { i };
            let Some(d) = date.with_day(day) else {
                continue;
            };
            if self.rule.matches_day(self.start.date(), d) {
                if let Some(t) = resolve_wall(d.and_time(self.start.time()), &self.zone)? {
                    left -= 1;
                    if left == 0 {
                        return Ok(Some(t));
                    }
                }
            }
        }
        Ok(None)
    }

    fn candidate(&self, date: NaiveDate) -> Result<Option<DateTime<Utc>>, String> {
        let start = self.start.date();
        if self.rule.months != 0 && self.rule.months & (1 << date.month()) == 0 {
            return Ok(None);
        }
        if let Some(n) = self.rule.position {
            return self.positioned(date, n);
        }
        let matches = match self.rule.freq {
            Frequency::Fixed(_) => true,
            Frequency::Weekly if self.rule.weekdays != 0 => self.rule.matches_weekday(date),
            Frequency::Weekly => date.weekday() == start.weekday(),
            // A bare yearly rule inherits both month and day. BYMONTHDAY
            // without BYMONTH expands across all months of each active year.
            Frequency::Yearly
                if self.rule.months == 0
                    && self.rule.month_days == 0
                    && self.rule.from_end == 0
                    && self.rule.weekdays == 0
                    && self.rule.ordinals.is_none() =>
            {
                date.month() == start.month() && date.day() == start.day()
            }
            Frequency::Monthly | Frequency::Yearly => self.rule.matches_day(start, date),
        };
        if matches {
            resolve_wall(date.and_time(self.start.time()), &self.zone)
        } else {
            Ok(None)
        }
    }

    // An RDATE may be later than a still unseen RRULE instance.
    // Stop only when further dates cannot win.
    fn insert(&self, out: &mut Page<'_>, t: DateTime<Utc>) -> bool {
        !self.excluded.contains(&t) && out.insert(t)
    }

    /// Find the next instant strictly after the cursor without allocating
    /// a preview vector. None indicates exhaustion within the civil horizon.
    pub fn next_after(&self, after: DateTime<Utc>) -> Result<Option<DateTime<Utc>>, String> {
        let mut slots = [DateTime::<Utc>::MIN_UTC];
        let mut page = Page {
            slots: &mut slots,
            used: 0,
        };
        self.fill(after, &mut page)?;
        Ok((page.used != 0).then_some(slots[0]))
    }

    /// Return at most 100 distinct instants strictly after the UTC cursor.
    /// Exhaustion yields a short or empty page. COUNT applies only to the RRULE.
    pub fn preview(
        &self,
        after: DateTime<Utc>,
        count: usize,
    ) -> Result<Vec<DateTime<Utc>>, String> {
        if !(1..=100).contains(&count) {
            return Err("preview count must be in 1..100".into());
        }
        let mut slots = vec![DateTime::<Utc>::MIN_UTC; count];
        let mut page = Page {
            slots: &mut slots,
            used: 0,
        };
        self.fill(after, &mut page)?;
        let used = page.used;
        slots.truncate(used);
        Ok(slots)
    }

    fn fill(&self, after: DateTime<Utc>, out: &mut Page<'_>) -> Result<(), String> {
        let count = out.slots.len();
        for &t in self
            .extra
            .range((std::ops::Bound::Excluded(after), std::ops::Bound::Unbounded))
        {
            if self.insert(out, t) {
                break;
            }
        }
        let start = self.start.date();

        if let Some(clock) = &self.rule.clock {
            return self.clock_page(clock, after, out);
        }
        if let Frequency::Fixed(step) = self.rule.freq {
            self.stride_page(after, out, step * i64::from(self.rule.interval))?;
            return Ok(());
        }
        let offset = self.zone.offsets[0];
        let earliest = after
            .checked_add_signed(chrono::TimeDelta::seconds(offset))
            .unwrap_or(DateTime::<Utc>::MIN_UTC);
        let mut date = start.max(earliest.date_naive());
        if date.year() > 2100 {
            return Ok(());
        }
        let mut until = self.rule.until;
        if let Some(limit) = self.rule.count {
            // At most one occurrence per local day. Include enough room
            // for a cursor within the widest IANA offset range and EXDATE.
            let prior = (date - start).num_days() as usize + 3;
            if prior + count + self.excluded.len() > limit as usize {
                until = self
                    .terminal
                    .get_or_init(|| self.calendar_end(limit))
                    .clone()?;
            }
        }
        if until.is_some_and(|end| end <= after) {
            return Ok(());
        }
        while date.year() <= 2100 {
            let period = self.rule.period(start, date);
            if period.is_multiple_of(self.rule.interval) {
                if let Some(t) = self.candidate(date)? {
                    if until.is_some_and(|end| t > end) {
                        break;
                    }
                    if t > after && self.insert(out, t) {
                        break;
                    }
                }
            }
            // Scan valid civil dates instead of adding a month to an
            // out-of-range day. Positional queries need just one seek/month.
            date = if self.rule.position.is_some() {
                date.with_day(1)
                    .and_then(|first| first.checked_add_months(chrono::Months::new(1)))
            } else {
                date.succ_opt()
            }
            .ok_or("civil date overflow")?;
        }
        Ok(())
    }
}
