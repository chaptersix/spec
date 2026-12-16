use crate::{at, Calendar, Result, TransitionRule, Zone};
use chrono::{Datelike, NaiveDate};
use tz::timezone::RuleDay;

/// Treatment of a calendar inclusion whose wall time does not exist.
#[derive(Debug, Clone, Copy, Default, Eq, PartialEq)]
pub enum GapPolicy {
    /// Omit the missing label (legacy behavior).
    #[default]
    Skip,
    /// Advance by the full offset increase.
    ShiftForward,
    /// Retreat by the full offset increase.
    ShiftBackward,
    /// Collapse all matching labels onto the transition instant.
    NextValid,
}

impl GapPolicy {
    // The offset range bounds the displacement of any missing label. Look
    // behind the cursor for forward shifts, past the best for backward ones.
    pub(super) fn adjusted_next(
        self,
        cal: &Calendar,
        zone: &Zone,
        cursor: i64,
        mut best: i64,
    ) -> Result<i64> {
        let span = zone.offsets[zone.offsets.len() - 1] - zone.offsets[0];
        visit_gaps(
            zone,
            cursor - span,
            best.saturating_add(span),
            |t, old, new| {
                if t - span >= best {
                    return Ok(false);
                }
                best = self.window(cal, cursor, best, t, old, new)?;
                Ok(true)
            },
        )?;
        Ok(best)
    }

    // Missing labels lie in [t+old, t+new). Searching that slice at a
    // virtual fixed offset produces the adjusted UTC instants directly,
    // avoiding enumeration even when every second maps onto the same t.
    fn window(
        self,
        cal: &Calendar,
        cursor: i64,
        best: i64,
        t: i64,
        old: i64,
        new: i64,
    ) -> Result<i64> {
        let width = new - old;
        let (start, stop, offset) = match self {
            Self::Skip => return Ok(best),
            Self::ShiftBackward => (t - width, t, new),
            Self::ShiftForward => (t, t + width, old),
            Self::NextValid if cursor < t && t < best => (t, t + width, old),
            Self::NextValid => return Ok(best),
        };
        let floor = cursor.max(start - 1);
        let limit = if self == Self::NextValid {
            stop
        } else {
            stop.min(best)
        };
        if floor + 1 >= limit {
            return Ok(best);
        }
        let candidate = cal.search(floor, None, limit, std::iter::once(offset))?;
        Ok(if candidate == limit {
            best
        } else if self == Self::NextValid {
            t
        } else {
            candidate
        })
    }
}

// Visit positive offset changes strictly inside a UTC range. A false
// response stops the search. Used for both native gap policies and RRULE rank.
pub(super) fn visit_gaps(
    zone: &Zone,
    lower: i64,
    upper: i64,
    mut f: impl FnMut(i64, i64, i64) -> Result<bool>,
) -> Result<()> {
    if zone.offsets.len() == 1 || lower >= upper {
        return Ok(());
    }
    let mut visit = |t| {
        if t >= upper {
            return Ok(false);
        }
        #[cfg(test)]
        crate::work::TRANSITIONS.with(|c| c.set(c.get() + 1));
        let old = zone.offset(t - 1)?;
        let new = zone.offset(t)?;
        if old < new {
            f(t, old, new)
        } else {
            Ok(true)
        }
    };
    let rules = zone.rules.as_ref();
    let table = rules.transitions();
    let i = table.partition_point(|tr| tr.unix_leap_time() <= lower);
    for tr in &table[i..] {
        let t = tr.unix_leap_time();
        if !visit(t)? {
            return Ok(());
        }
    }

    // tzdb compresses recurring future transitions into a POSIX rule.
    // Negative DST (e.g. Dublin) can put the increase at DST end.
    if let Some(TransitionRule::Alternate(rule)) = rules.extra_rule() {
        let after = table
            .last()
            .map_or(lower, |tr| lower.max(tr.unix_leap_time()));
        if after >= upper {
            return Ok(());
        }
        let std = rule.std().ut_offset();
        let dst = rule.dst().ut_offset();
        if std == dst {
            return Ok(());
        }
        let (day, clock, offset) = if dst > std {
            (rule.dst_start(), rule.dst_start_time(), std)
        } else {
            (rule.dst_end(), rule.dst_end_time(), dst)
        };
        // Transition times can spill across year boundaries.
        for year in at(after)?.year() - 1..=2101 {
            let t = transition_midnight(day, year)? + i64::from(clock) - i64::from(offset);
            if t > after && !visit(t)? {
                break;
            }
        }
    }
    Ok(())
}

// tz-rs exposes RuleDay fields but keeps its date conversion private.
fn transition_midnight(day: &RuleDay, year: i32) -> Result<i64> {
    let (date, days) = match day {
        RuleDay::Julian0WithLeap(d) => (NaiveDate::from_yo_opt(year, 1), i64::from(d.get())),
        RuleDay::Julian1WithoutLeap(d) => {
            let n = u32::from(d.get());
            let leap = NaiveDate::from_ymd_opt(year, 2, 29).is_some();
            (
                NaiveDate::from_yo_opt(year, n + u32::from(leap && n >= 60)),
                0,
            )
        }
        RuleDay::MonthWeekDay(d) => {
            let month = u32::from(d.month());
            let first =
                NaiveDate::from_ymd_opt(year, month, 1).ok_or("invalid transition month")?;
            let mut n = 1
                + (u32::from(d.week_day()) + 7 - first.weekday().num_days_from_sunday()) % 7
                + 7 * (u32::from(d.week()) - 1);
            // Week 5 denotes the last occurrence of the weekday.
            if n > 28 && NaiveDate::from_ymd_opt(year, month, n).is_none() {
                n -= 7;
            }
            (NaiveDate::from_ymd_opt(year, month, n), 0)
        }
    };
    Ok(date
        .ok_or("invalid transition date")?
        .and_time(chrono::NaiveTime::MIN)
        .and_utc()
        .timestamp()
        + days * 86400)
}
