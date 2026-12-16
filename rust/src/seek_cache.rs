use super::{Candidate, CompileError, NumericOccurrence, Plan, WARNING_THRESHOLD};
use chrono::{DateTime, Utc};
use std::collections::VecDeque;

struct Entry {
    after: i64,
    candidate: Option<Candidate>,
}

/// Bounded, single-owner storage for overlapping searches on one immutable plan.
/// Reuse across seeds is safe because each hit draws jitter from the current seed.
pub struct SeekCache<'p> {
    plan: &'p Plan<'p>,
    entries: VecDeque<Entry>,
    slots: usize,
    hash: Vec<u8>,
}

impl Plan<'_> {
    /// Create a cache for arbitrary, possibly backward seeks. Use a small slot
    /// count for repeated reads. Zero forwards each request to the evaluator.
    ///
    /// ```
    /// use temporal_schedule_spec::{timestamp, Plan};
    /// let plan = Plan::compile(r#"{"cronString":["@daily"]}"#).unwrap();
    /// let mut cache = plan.seek_cache(4);
    /// let after = timestamp("2026-01-01T00:00:00Z").unwrap();
    /// let next = cache.seek(after, "owner").unwrap().unwrap();
    /// assert_eq!(next.nominal, timestamp("2026-01-02T00:00:00Z").unwrap());
    /// ```
    pub fn seek_cache(&self, slots: usize) -> SeekCache<'_> {
        SeekCache::new(self, slots)
    }
}

impl<'p> SeekCache<'p> {
    /// Equivalent to [Plan::seek_cache].
    pub fn new(plan: &'p Plan<'p>, slots: usize) -> Self {
        Self {
            plan,
            entries: VecDeque::with_capacity(slots),
            slots,
            hash: Vec::new(),
        }
    }

    /// Configured jitter in milliseconds, before the raw successor cap.
    pub fn jitter_ms(&self) -> i64 {
        self.plan.jitter
    }

    /// Return the first occurrence strictly after the cursor, or Ok(None)
    /// on exhaustion. A failed evaluation never enters the cache.
    pub fn seek(
        &mut self,
        after: DateTime<Utc>,
        seed: &str,
    ) -> Result<Option<NumericOccurrence>, CompileError> {
        if self.slots == 0 {
            return match self.plan.occurrences(after, seed).next() {
                None | Some(Err(CompileError::NoMatch)) => Ok(None),
                Some(result) => result.map(Some),
            };
        }

        let key = after.timestamp();
        let item = if let Some(entry) = self.entries.iter().find(|entry| {
            entry.after == key
                || (entry.after < key
                    && entry.candidate.is_none_or(|x| {
                        (!x.warning || self.plan.dense_utc) && key < x.nominal.timestamp()
                    }))
        }) {
            entry.candidate.map(|mut x| {
                // A later cursor can only reduce rejections. For dense UTC
                // each intervening second is a rejection. Recompute on a copy
                // so an earlier cursor still sees the original warning.
                if x.warning && entry.after != key {
                    x.warning = x.nominal.timestamp() - key > WARNING_THRESHOLD as i64;
                }
                x
            })
        } else {
            let candidate = self
                .plan
                .occurrences(after, "")
                .candidate()
                .map_err(CompileError::Invalid)?;
            if self.entries.len() == self.slots {
                self.entries.pop_back();
            }
            self.entries.push_front(Entry {
                after: key,
                candidate,
            });
            candidate
        };
        self.hash.clear();
        Ok(item.map(|x| x.resolve(seed, &mut self.hash)))
    }
}
