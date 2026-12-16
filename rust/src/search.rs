use super::{at, CompileError, NumericOccurrence, Plan, Result, WARNING_THRESHOLD};
use chrono::{DateTime, Datelike, Utc};
use std::task::Poll;

type Outcome = std::result::Result<Option<NumericOccurrence>, CompileError>;

/// A single exclusive lookup that retains partial work until completion or drop.
/// The cursor and policy are fixed when [Plan::search] is called.
pub struct Search<'p> {
    plan: &'p Plan<'p>,
    seed: &'p str,
    cursor: i64,
    skipped: u64,
    phase: Phase,
}

enum Phase {
    // Only the current source has been ruled out through floor. The global
    // cursor stays put until all sources have contributed to the minimum.
    Raw {
        source: usize,
        floor: i64,
        best: i64,
        lookahead: bool,
    },
    Exclude(DateTime<Utc>, usize),
    Skip(DateTime<Utc>, usize),
    Done(Outcome),
}

impl Phase {
    fn raw(cursor: i64, lookahead: bool) -> Self {
        Self::Raw {
            source: 0,
            floor: cursor,
            best: i64::MAX,
            lookahead,
        }
    }
}

impl Plan<'_> {
    /// Start a cooperative search without allocating a task or spawning a thread.
    pub fn search<'p>(&'p self, after: DateTime<Utc>, seed: &'p str) -> Search<'p> {
        let cursor = after.timestamp().max(self.start - 1);
        Search {
            plan: self,
            seed,
            cursor,
            skipped: 0,
            phase: Phase::raw(cursor, false),
        }
    }
}

impl Search<'_> {
    /// Run up to `budget` steps. Poll cancellation before each step. Pending
    /// preserves all progress and can be retried with a new budget or callback.
    /// Ready returns Ok(None) at exhaustion and is stable across repeated calls.
    ///
    /// ```
    /// use std::task::Poll;
    /// use temporal_schedule_spec::{Plan, timestamp};
    /// let plan = Plan::compile(r#"{"cronString":["@daily"]}"#).unwrap();
    /// let after = timestamp("2026-01-01T00:00:00Z").unwrap();
    /// let mut search = plan.search(after, "owner");
    /// assert!(search.resume(64, || true).is_pending());
    /// let Poll::Ready(Ok(Some(event))) = search.resume(64, || false) else { panic!() };
    /// assert!(event.next > after);
    /// ```
    pub fn resume(&mut self, budget: usize, mut canceled: impl FnMut() -> bool) -> Poll<Outcome> {
        if let Phase::Done(result) = &self.phase {
            return Poll::Ready(result.clone());
        }
        for _ in 0..budget {
            if canceled() {
                break;
            }
            self.phase = match self.step() {
                Ok(phase) => phase,
                Err(e) => Phase::Done(Err(CompileError::Invalid(e))),
            };
            if let Phase::Done(result) = &self.phase {
                return Poll::Ready(result.clone());
            }
        }
        Poll::Pending
    }

    fn finish(&self, following: i64) -> Result<Phase> {
        let item = self
            .plan
            .candidate(at(self.cursor)?, following, self.skipped);
        Ok(Phase::Done(Ok(Some(
            item.resolve(self.seed, &mut Vec::new()),
        ))))
    }

    fn step(&mut self) -> Result<Phase> {
        let p = self.plan;
        match self.phase {
            Phase::Raw {
                source,
                floor,
                mut best,
                lookahead,
            } => {
                if p.weekly_utc.is_some() {
                    best = p.raw(self.cursor, &mut [])?;
                } else if let Some(&(d, phase)) = p.intervals.get(source) {
                    best = best.min(super::interval_next(self.cursor, d, phase));
                    return Ok(Phase::Raw {
                        source: source + 1,
                        floor: self.cursor,
                        best,
                        lookahead,
                    });
                } else if let Some(cal) = p.include.get(source - p.intervals.len()) {
                    // Limit a sparse calendar scan to one UTC day per slice
                    // of work. A tighter bound from a competing source wins.
                    // Include local 2100 and the full DST displacement margin.
                    let horizon = super::CALENDAR_END - p.zone.offsets[0] + 2 * 86400;
                    let end = best.min(horizon);
                    let limit = end.min(floor + 86401);
                    if floor + 1 < limit {
                        let t = p.calendar_next(cal, floor, limit)?;
                        if t == limit && limit < end {
                            return Ok(Phase::Raw {
                                source,
                                floor: limit - 1,
                                best,
                                lookahead,
                            });
                        }
                        if t < limit {
                            best = t;
                        }
                    }
                    return Ok(Phase::Raw {
                        source: source + 1,
                        floor: self.cursor,
                        best,
                        lookahead,
                    });
                }
                if lookahead {
                    return self.finish(best);
                }
                if best == i64::MAX || best > p.end || at(best)?.year() > 2100 {
                    return Ok(Phase::Done(Ok(None)));
                }
                self.cursor = best;
                let local = if p.exclude.is_empty() {
                    at(best)?
                } else {
                    at(best + p.zone.offset(best)?)?
                };
                Ok(Phase::Exclude(local, 0))
            }
            Phase::Exclude(local, i) => {
                if let Some(c) = p.exclude.get(i) {
                    if c.matches(local) {
                        self.skipped += 1;
                        #[cfg(test)]
                        crate::work::REJECTED.with(|v| v.set(v.get() + 1));
                        if p.dense_utc || self.skipped >= WARNING_THRESHOLD {
                            return Ok(Phase::Skip(local, 0));
                        }
                        return Ok(Phase::raw(self.cursor, false));
                    }
                    return Ok(Phase::Exclude(local, i + 1));
                }
                if p.jitter > 0 {
                    Ok(Phase::raw(self.cursor, true))
                } else {
                    self.finish(i64::MAX)
                }
            }
            Phase::Skip(local, i) => {
                if let Some(proof) = p.full_days.get(i) {
                    let Some(last) = p.skip_proof(proof, self.cursor, local) else {
                        return Ok(Phase::Skip(local, i + 1));
                    };
                    if p.dense_utc {
                        self.skipped += (last - self.cursor) as u64;
                    }
                    self.cursor = last;
                }
                Ok(Phase::raw(self.cursor, false))
            }
            Phase::Done(_) => unreachable!(),
        }
    }
}
