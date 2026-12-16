//! Civil-time expansion. A date contributes a product of three masks.
//! For subdaily frequencies the active unit must also lie on DTSTART's
//! interval lattice. Lower fields expand independently within that unit.
use super::{Frequency, Page, Plan};
use crate::{at, wall::bounds, Result};
use chrono::{DateTime, Datelike, NaiveDate, NaiveDateTime, Timelike, Utc};

const DAY: i64 = 86400;
const END: i64 = 4_133_980_800; // 2101-01-01 in civil seconds

#[derive(Default, Clone)]
pub(super) struct Clock {
    pub hours: u64,
    pub minutes: u64,
    pub seconds: u64,
    unit: i64,
    interval: i64,
    phase: i64,
    pattern: u64,
    uniform_step: Option<i64>,
}

pub(super) fn parse(s: &str, limit: u32) -> Result<u64> {
    let mut bits = 0;
    for item in s.split(',') {
        if !(1..=2).contains(&item.len()) || !item.bytes().all(|b| b.is_ascii_digit()) {
            return Err("expected one or two clock digits".into());
        }
        let n = item.parse::<u32>().map_err(|_| "invalid clock number")?;
        if n >= limit || bits & (1 << n) != 0 {
            return Err("duplicate or out-of-range clock selector".into());
        }
        bits |= 1 << n;
    }
    Ok(bits)
}

fn take_first(mask: &mut u64) -> i64 {
    let bit = mask.trailing_zeros();
    *mask &= *mask - 1;
    i64::from(bit)
}

fn gcd(mut a: i64, mut b: i64) -> i64 {
    while b != 0 {
        (a, b) = (b, a % b);
    }
    a
}

impl Clock {
    fn set_interval(&mut self, interval: i64) {
        self.interval = interval;
        self.pattern = (0..60)
            .step_by(interval as usize)
            .fold(0, |bits, i| bits | (1 << i));
    }

    pub(super) fn bind(
        &mut self,
        start: NaiveDateTime,
        freq: &Frequency,
        interval: u32,
    ) -> Result<()> {
        let unit = match freq {
            Frequency::Fixed(n) => *n,
            _ => DAY,
        };
        for (field, size, n, limit) in [
            (&mut self.hours, 3600, start.hour(), 24),
            (&mut self.minutes, 60, start.minute(), 60),
            (&mut self.seconds, 1, start.second(), 60),
        ] {
            if *field == 0 {
                *field = if size >= unit {
                    (1 << limit) - 1
                } else {
                    1 << n
                };
            }
            if *field & (1 << n) == 0 {
                return Err("DTSTART must match clock selectors".into());
            }
        }
        if unit < DAY && interval > 1 {
            self.unit = unit;
            self.set_interval(i64::from(interval));
            self.phase = start.and_utc().timestamp() / unit;
        }
        if unit < DAY {
            self.uniform_step = self.uniform_stride(unit, i64::from(interval));
        }
        Ok(())
    }

    // If every label is congruent modulo DAY / cardinality, the product
    // fills that lattice exactly. Intersect with DTSTART's phase by LCM.
    // Multiple expansions in an active subdaily unit can have different
    // phases when INTERVAL > 1, so leave those to the general selector.
    fn uniform_stride(&self, unit: i64, interval: i64) -> Option<i64> {
        let n = i64::from(self.capacity());
        if DAY % n != 0 {
            return None;
        }
        let spacing = DAY / n;
        for (mut mask, weight) in [(self.hours, 3600), (self.minutes, 60), (self.seconds, 1)] {
            if interval > 1 && weight < unit && mask.count_ones() != 1 {
                return None;
            }
            let first = take_first(&mut mask);
            while mask != 0 {
                if (take_first(&mut mask) - first) * weight % spacing != 0 {
                    return None;
                }
            }
        }
        if interval == 1 {
            return Some(spacing);
        }
        let step = interval * unit;
        Some(step / gcd(step, spacing) * spacing)
    }

    // In a complete cycle through the active unit's residues we can
    // hit each selected residue at most once. Ignoring higher filters
    // gives a cheap upper bound even for large coprime intervals.
    fn prior_bound(&self, start: i64, floor: i64) -> i64 {
        let span = floor - start;
        let days = floor / DAY - start / DAY + 1;
        let mut prior = span.min(days * i64::from(self.capacity()));
        if self.unit != 0 {
            let (base, mask, expand) = match self.unit {
                1 => (60, self.seconds, 1),
                60 => (60, self.minutes, self.seconds.count_ones()),
                _ => (
                    24,
                    self.hours,
                    self.minutes.count_ones() * self.seconds.count_ones(),
                ),
            };
            let periods = (floor / self.unit - start / self.unit) / self.interval + 1;
            let cycle = base / gcd(base, self.interval);
            let hits = ((periods + cycle - 1) / cycle * i64::from(mask.count_ones())).min(periods);
            prior = prior.min(hits * i64::from(expand));
        }
        prior
    }

    // A clock field spans at most 60 consecutive units. Align a precomputed
    // periodic bit pattern to the start of its containing hour/minute/day.
    fn align(&self, mask: u64, unit: i64, base: i64) -> u64 {
        if self.unit != unit {
            return mask;
        }
        let shift = (self.phase - base / unit).rem_euclid(self.interval);
        mask & self.pattern.checked_shl(shift as u32).unwrap_or(0)
    }

    fn capacity(&self) -> u32 {
        self.hours.count_ones() * self.minutes.count_ones() * self.seconds.count_ones()
    }

    // Select the nth label in a gap-free, half-open portion of a month.
    // On exhaustion subtract the entire portion's cardinality from rank.
    fn select(&self, month: i64, mut dates: u32, lo: i64, hi: i64, rank: &mut u32) -> Option<i64> {
        if lo >= hi {
            return None;
        }
        dates &= u32::MAX << ((lo - month) / DAY);
        let per_day = self.capacity();
        while dates != 0 {
            #[cfg(test)]
            crate::work::DAYS.with(|c| c.set(c.get() + 1));
            let day = month + DAY * i64::from(dates.trailing_zeros());
            dates &= dates - 1;
            if day >= hi {
                break;
            }
            if self.unit == 0 && day >= lo && day + DAY <= hi && *rank > per_day {
                *rank -= per_day;
                continue;
            }
            let mut hours =
                self.align(self.hours, 3600, day) & (u64::MAX << ((lo - day).max(0) / 3600));
            while hours != 0 {
                let hour = day + take_first(&mut hours) * 3600;
                if hour >= hi {
                    return None;
                }
                let mut minutes =
                    self.align(self.minutes, 60, hour) & (u64::MAX << ((lo - hour).max(0) / 60));
                if self.unit != 1 && hour >= lo && hour + 3600 <= hi {
                    let n = minutes.count_ones() * self.seconds.count_ones();
                    if *rank > n {
                        *rank -= n;
                        continue;
                    }
                }
                while minutes != 0 {
                    let minute = hour + take_first(&mut minutes) * 60;
                    if minute >= hi {
                        return None;
                    }
                    let mut seconds = self.align(self.seconds, 1, minute)
                        & (u64::MAX << (lo - minute).max(0))
                        & ((1u64 << (hi - minute).min(60)) - 1);
                    let n = seconds.count_ones();
                    if *rank > n {
                        *rank -= n;
                        continue;
                    }
                    for _ in 1..*rank {
                        seconds &= seconds - 1;
                    }
                    return Some(minute + i64::from(seconds.trailing_zeros()));
                }
            }
        }
        None
    }
}

impl Plan<'_> {
    // All masks are calendar selectors. Remove skipped labels before ranking
    // either BYSETPOS or COUNT. Repeated labels have one first UTC copy.
    fn select_month(
        &self,
        clock: &Clock,
        first: NaiveDate,
        dates: u32,
        floor: i64,
        rank: &mut u32,
    ) -> Result<Option<i64>> {
        let month = first.and_hms_opt(0, 0, 0).unwrap().and_utc().timestamp();
        let end = month + DAY * i64::from(first.num_days_in_month());
        let mut lo = month.max(floor);
        if dates == 0 || lo >= end {
            return Ok(None);
        }
        let mut hit = None;
        self.gaps(lo, end, |left, right| {
            if hit.is_none() {
                hit = clock.select(month, dates, lo, left, rank);
                lo = right;
            }
            Ok(())
        })?;
        Ok(hit.or_else(|| clock.select(month, dates, lo, end, rank)))
    }

    fn clock_position(
        &self,
        clock: &Clock,
        first: NaiveDate,
        dates: u32,
        pos: i32,
    ) -> Result<Option<i64>> {
        let mut rank = pos.unsigned_abs();
        if pos < 0 {
            // Count at most 31*86400 labels by mask population, then
            // translate a reverse position to a forward rank.
            let mut left = u32::MAX;
            self.select_month(clock, first, dates, 0, &mut left)?;
            let size = u32::MAX - left;
            if size < rank {
                return Ok(None);
            }
            rank = size - rank + 1;
        }
        self.select_month(clock, first, dates, 0, &mut rank)
    }

    pub(super) fn clock_matches(&self, clock: &Clock) -> Result<bool> {
        let first = self.start.date().with_day(1).unwrap();
        let dates = self.month_mask(first);
        if let Some(pos) = self.rule.position {
            return Ok(self.clock_position(clock, first, dates, pos)?
                == Some(self.start.and_utc().timestamp()));
        }
        Ok(dates & (1 << self.start.day0()) != 0)
    }

    // With no date filters, a subdaily grid repeats after LCM(day, step).
    // Every reachable clock label appears once per cycle. Count those
    // labels on a single day using the common divisor as alignment.
    fn skip_cycles(&self, clock: &Clock, start: i64, rank: &mut u32) -> Result<i64> {
        if clock.unit == 0 || *rank <= 1 {
            return Ok(start);
        }
        let divisor = gcd(DAY / clock.unit, clock.interval);
        let span = DAY * (clock.interval / divisor);
        let day = start / DAY * DAY;
        let mut reduced = clock.clone();
        reduced.set_interval(divisor);
        let mut left = u32::MAX;
        reduced.select(day, 1, day, day + DAY, &mut left);
        let size = u32::MAX - left;
        // The synchronized DTSTART guarantees at least one reachable label.
        let cycles = i64::from((*rank - 1) / size).min((END - start) / span);
        if cycles == 0 {
            return Ok(start);
        }
        #[cfg(test)]
        crate::work::CYCLES.with(|c| c.set(c.get() + cycles));
        let end = start + cycles * span;
        *rank -= cycles as u32 * size;
        // These missing labels didn't consume COUNT. Restore their slots.
        self.gaps(start, end, |mut lo, hi| {
            while lo < hi {
                let base = lo / DAY * DAY;
                let stop = hi.min(base + DAY);
                let mut left = u32::MAX;
                clock.select(base, 1, lo, stop, &mut left);
                *rank += u32::MAX - left;
                lo = stop;
            }
            Ok(())
        })?;
        Ok(end)
    }

    // The same traversal locates a single COUNT cutoff or fills a page.
    fn clock_seek(
        &self,
        clock: &Clock,
        floor: i64,
        rank: &mut u32,
        until: Option<DateTime<Utc>>,
        mut emit: impl FnMut(DateTime<Utc>) -> bool,
    ) -> Result<()> {
        if floor >= END {
            return Ok(());
        }
        let mut first = at(floor)?.date_naive().with_day(1).unwrap();
        let mut lo = floor;
        while first.year() <= 2100 {
            #[cfg(test)]
            crate::work::MONTHS.with(|c| c.set(c.get() + 1));
            let dates = self.month_mask(first);
            loop {
                if dates == 0 {
                    break;
                }
                let label = if let Some(pos) = self.rule.position {
                    let Some(t) = self.clock_position(clock, first, dates, pos)? else {
                        break;
                    };
                    if t < lo {
                        break;
                    }
                    if *rank > 1 {
                        *rank -= 1;
                        break;
                    }
                    t
                } else {
                    let Some(t) = self.select_month(clock, first, dates, lo, rank)? else {
                        break;
                    };
                    t
                };
                let t = at(bounds(label, &self.zone)?
                    .ok_or("clock selection in gap")?
                    .0)?;
                if until.is_some_and(|end| t > end) || emit(t) {
                    return Ok(());
                }
                if self.rule.position.is_some() {
                    break;
                }
                lo = label + 1;
            }
            first = first
                .checked_add_months(chrono::Months::new(1))
                .ok_or("month overflow")?;
            if until.is_some_and(|u| {
                first.and_hms_opt(0, 0, 0).unwrap().and_utc().timestamp() > u.timestamp() + DAY
            }) {
                break;
            }
        }
        Ok(())
    }

    pub(super) fn clock_page(
        &self,
        clock: &Clock,
        after: DateTime<Utc>,
        out: &mut Page<'_>,
    ) -> Result<()> {
        if let Some(step) = clock.uniform_step {
            return self.stride_page(after, out, step);
        }
        let start = self.start.and_utc().timestamp();
        if after.timestamp() >= END + DAY {
            return Ok(());
        }
        let floor = if after.timestamp() < start - DAY {
            start
        } else {
            self.civil_floor(after.timestamp())?.max(start)
        };
        let mut until = self.rule.until;
        if let Some(mut count) = self.rule.count {
            if clock.prior_bound(start, floor) + (out.slots.len() + self.excluded.len()) as i64
                > i64::from(count)
            {
                until = self
                    .terminal
                    .get_or_init(|| {
                        let mut result = None;
                        let from = self.skip_cycles(clock, start, &mut count)?;
                        self.clock_seek(clock, from, &mut count, None, |t| {
                            result = Some(t);
                            true
                        })?;
                        Ok(result)
                    })
                    .clone()?;
            }
        }
        if until.is_some_and(|u| u <= after) {
            return Ok(());
        }
        self.clock_seek(clock, floor, &mut 1, until, |t| {
            t > after && self.insert(out, t)
        })
    }
}
