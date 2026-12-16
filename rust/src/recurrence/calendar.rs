//! Locate a calendar COUNT boundary by ranking month-sized sets of days.
//! No occurrence vectors or per-date timezone lookups are needed.
use super::{Frequency, Plan};
use crate::{at, wall::resolve_wall, Result};
use chrono::{DateTime, Datelike, NaiveDate, Timelike, Utc};

fn nth(mut mask: u32, n: u32) -> u32 {
    if n == 0 || n > mask.count_ones() {
        return 0;
    }
    for _ in 1..n {
        mask &= mask - 1;
    }
    mask & mask.wrapping_neg()
}

impl Plan<'_> {
    // Bit 0 is day 1. Weekday ordinals are civil selectors, so process
    // them before removing gaps. Positional selection is applied afterwards.
    pub(super) fn month_mask(&self, first: NaiveDate) -> u32 {
        let rule = &self.rule;
        let start = self.start.date();
        let days = u32::from(first.num_days_in_month());
        let all = (1u32 << days) - 1;
        if rule.freq == Frequency::Weekly {
            let wkst = rule.week_start;
            let back = first.weekday().days_since(wkst) as i64;
            let start_back = start.weekday().days_since(wkst) as i64;
            let first_week = ((first - start).num_days() - back + start_back) / 7;
            let mut mask = 0;
            let mut week = first_week;
            let mut day = -back;
            let mut bits = 0u32;
            for i in 0..7 {
                let wd = (wkst.num_days_from_monday() + i) % 7;
                if (rule.weekdays == 0 && wd == start.weekday().num_days_from_monday())
                    || rule.weekdays & (1 << wd) != 0
                {
                    bits |= 1 << i;
                }
            }
            while day < i64::from(days) {
                if week >= 0 && week % i64::from(rule.interval) == 0 {
                    mask |= if day < 0 { bits >> (-day) } else { bits << day };
                }
                week += 1;
                day += 7;
            }
            return mask & all;
        }
        let fixed = matches!(rule.freq, Frequency::Fixed(_));
        if (!fixed
            && !rule
                .period(start, first.max(start))
                .is_multiple_of(rule.interval))
            || (rule.months != 0 && rule.months & (1 << first.month()) == 0)
        {
            return 0;
        }
        let has_weekday = rule.weekdays != 0 || rule.ordinals.is_some();
        let mut mask = if rule.month_days != 0 || rule.from_end != 0 {
            all & ((rule.month_days >> 1) | (rule.from_end.reverse_bits() >> (31 - days)))
        } else if has_weekday || fixed {
            all
        } else {
            if rule.freq == Frequency::Yearly && rule.months == 0 && first.month() != start.month()
            {
                return 0;
            }
            all & (1 << start.day0())
        };
        if rule.freq == Frequency::Fixed(86400) && rule.interval > 1 {
            let offset = (start - first)
                .num_days()
                .rem_euclid(i64::from(rule.interval)) as u32;
            let mut aligned = 0;
            for day in (offset..days).step_by(rule.interval as usize) {
                aligned |= 1 << day;
            }
            mask &= aligned;
        }
        if has_weekday && rule.ordinals.is_none() {
            // Rotate Monday-based bits to the first of this month. Repeat
            // that 7-bit pattern through the end of a 31-day month.
            let wd = first.weekday().num_days_from_monday();
            let bits = u32::from(rule.weekdays);
            let week = ((bits >> wd) | (bits << (7 - wd))) & 127;
            mask &= week.wrapping_mul(0x1020_4081);
        } else if has_weekday {
            let mut candidates = mask;
            while candidates != 0 {
                let day = candidates.trailing_zeros();
                if !rule.matches_weekday(first.with_day0(day).unwrap()) {
                    mask &= !(1 << day);
                }
                candidates &= candidates - 1;
            }
        }
        mask
    }

    // One transient 12-word mask per active year. Only gaps containing
    // the rule's time of day can change rank. Include the full first month.
    fn year_gaps(&self, year: i32) -> Result<[u32; 12]> {
        let mut masks = [0; 12];
        let jan = |y| {
            NaiveDate::from_ymd_opt(y, 1, 1)
                .unwrap()
                .and_time(chrono::NaiveTime::MIN)
                .and_utc()
                .timestamp()
        };
        let clock = i64::from(self.start.time().num_seconds_from_midnight());
        self.gaps(jan(year), jan(year + 1), |lo, hi| {
            let mut t = lo + (clock - lo).rem_euclid(86400);
            while t < hi {
                let date = at(t)?;
                masks[date.month0() as usize] |= 1 << date.day0();
                t += 86400;
            }
            Ok(())
        })?;
        Ok(masks)
    }

    pub(super) fn calendar_end(&self, mut count: u32) -> Result<Option<DateTime<Utc>>> {
        let start = self.start.date();
        for year in start.year()..=2100 {
            let gaps = self.year_gaps(year)?;
            for month in 1..=12 {
                let first = NaiveDate::from_ymd_opt(year, month, 1).unwrap();
                if first.year() == start.year() && month < start.month() {
                    continue;
                }
                let mut mask = self.month_mask(first) & !gaps[(month - 1) as usize];
                if let Some(pos) = self.rule.position {
                    let n = if pos < 0 {
                        mask.count_ones() as i32 + 1 + pos
                    } else {
                        pos
                    };
                    mask = nth(mask, n.max(0) as u32);
                }
                if first < start {
                    mask &= u32::MAX << start.day0();
                }
                let matches = mask.count_ones();
                if count <= matches {
                    let day = nth(mask, count).trailing_zeros();
                    let date = first.with_day0(day).unwrap();
                    let last = resolve_wall(date.and_time(self.start.time()), &self.zone)?
                        .ok_or("terminal date in gap")?;
                    return Ok(Some(last));
                }
                count -= matches;
            }
        }
        // COUNT exceeds all dates in the supported range.
        Ok(None)
    }
}
