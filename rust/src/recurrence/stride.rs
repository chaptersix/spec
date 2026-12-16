//! Seek a sequence anchored in civil seconds. No UTC-duration stepping.
use super::Plan;
use crate::{at, gap::visit_gaps, wall::bounds, Result};
use chrono::{DateTime, Utc};

// Civil 2101-01-01T00:00:00.
const END: i64 = 4_133_980_800;

impl Plan<'_> {
    // Return the first possible civil second whose first UTC copy is
    // strictly after the cursor. Inside the second copy of a fold, all
    // remaining repeated labels have already fired on the first pass.
    pub(super) fn civil_floor(&self, cursor: i64) -> Result<i64> {
        let label = cursor + self.zone.offset(cursor)?;
        if let Some((first, _)) = bounds(label, &self.zone)? {
            if first < cursor {
                // IANA transitions in 2000..2100 are isolated within the
                // fold. Locate the end of the first UTC period logarithmically.
                let offset = label - first;
                let (mut lo, mut hi) = (first, cursor);
                while lo + 1 < hi {
                    let mid = lo + (hi - lo) / 2;
                    if self.zone.offset(mid)? == offset {
                        lo = mid
                    } else {
                        hi = mid
                    }
                }
                return Ok(hi + offset);
            }
        }
        Ok(label + 1)
    }

    // Half-open wall ranges use seconds on a nominal UTC clock.
    pub(super) fn gaps(
        &self,
        start: i64,
        end: i64,
        mut visit: impl FnMut(i64, i64) -> Result<()>,
    ) -> Result<()> {
        let z = &self.zone;
        visit_gaps(
            z,
            start - z.offsets[z.offsets.len() - 1] - 1,
            end - z.offsets[0],
            |t, old, new| {
                let left = (t + old).max(start);
                let right = (t + new).min(end);
                if left < right {
                    visit(left, right)?;
                }
                Ok(true)
            },
        )
    }

    // A skipped run of k grid points delays the final occurrence by k steps.
    // Each jump is processed at most once and only when COUNT can affect a page.
    fn stride_end(&self, count: u32, step: i64) -> Result<Option<DateTime<Utc>>> {
        let anchor = self.start.and_utc().timestamp();
        let mut label = anchor + (i64::from(count) - 1) * step;
        let index = |x: i64| (x.max(anchor) - anchor + step - 1) / step;
        let z = &self.zone;
        if label < END {
            visit_gaps(
                z,
                anchor - z.offsets[z.offsets.len() - 1] - 1,
                END - z.offsets[0],
                |t, old, new| {
                    if t + old > label {
                        return Ok(false);
                    }
                    label += (index(t + new) - index(t + old)) * step;
                    Ok(label < END)
                },
            )?;
        }
        if label >= END {
            return Ok(None);
        }
        Ok(Some(at(bounds(label, z)?
            .ok_or("terminal label in gap")?
            .0)?))
    }

    pub(super) fn stride_page(
        &self,
        after: DateTime<Utc>,
        out: &mut super::Page<'_>,
        step: i64,
    ) -> Result<()> {
        let anchor = self.start.and_utc().timestamp();
        if after.timestamp() >= END + 86400 {
            return Ok(());
        }
        let floor = if after.timestamp() < anchor - 86400 {
            anchor
        } else {
            self.civil_floor(after.timestamp())?
        };
        let index = |x: i64| (x.max(anchor) - anchor + step - 1) / step;
        let i = index(floor);
        let mut label = anchor + i * step;
        if label >= END {
            return Ok(());
        }
        let mut until = self.rule.until;
        if let Some(limit) = self.rule.count {
            // One instance per step is an upper bound. Only count gaps when
            // consuming this page could reach COUNT, including exclusions.
            if i + (out.slots.len() + self.excluded.len()) as i64 > i64::from(limit) {
                until = self
                    .terminal
                    .get_or_init(|| self.stride_end(limit, step))
                    .clone()?;
            }
        }
        while label < END {
            if let Some((first, _)) = bounds(label, &self.zone)? {
                let t = at(first)?;
                if until.is_some_and(|end| t > end) {
                    break;
                }
                if t > after && self.insert(out, t) {
                    break;
                }
                label += step;
            } else {
                // Jump over the entire missing window while retaining phase.
                let mut next = None;
                self.gaps(label, label + 172800, |_, hi| {
                    next.get_or_insert(hi);
                    Ok(())
                })?;
                label = anchor + index(next.ok_or("unresolved gap")?) * step;
            }
        }
        Ok(())
    }
}
