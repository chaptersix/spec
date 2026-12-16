//! Optional benchmark hook. Only the field intersection changes between kernels.
//! Each bit represents one complete input rule, preserving order and field correlation.
use super::{DateTime, Datelike, Plan, Timelike, Utc};

type Kernel = fn(&[u64], usize, &[usize; 7]) -> usize;
pub(super) struct Index {
    words: Vec<u64>,
    stride: usize,
    years: bool,
    kernel: Kernel,
}

// Rows for second, minute, hour, day (1-based), month (1-based), weekday and year.
const BASE: [usize; 7] = [0, 60, 120, 144, 176, 189, 196];

impl Plan<'_> {
    /// Benchmark only. Select a scalar or vector matcher before the first seek.
    #[doc(hidden)]
    pub fn index_exclusions(&mut self, padded: bool, kernel: Kernel) {
        let width = if padded { 4 } else { 1 };
        let stride = self.exclude.len().div_ceil(64 * width) * width;
        let years = self.exclude.iter().any(|c| c.years.is_some());
        let rows = BASE[6] + if years { 102 } else { 0 };
        let mut words = vec![0; stride * rows];
        for (i, cal) in self.exclude.iter().enumerate() {
            let mut set = |row: usize| words[row * stride + i / 64] |= 1u64 << (i % 64);
            for (base, mut bits) in BASE.iter().zip(cal.masks) {
                while bits != 0 {
                    set(base + bits.trailing_zeros() as usize);
                    bits &= bits - 1;
                }
            }
            if years {
                for y in 2000..=2100 {
                    if cal.year(y) {
                        set(BASE[6] + (y - 2000) as usize);
                    }
                }
                // Wildcards can match outside the explicit year range.
                if cal.years.is_none() {
                    set(BASE[6] + 101);
                }
            }
        }
        self.index = Some(Box::new(Index {
            words,
            stride,
            years,
            kernel,
        }));
    }
}

impl Index {
    pub(super) fn first(&self, t: DateTime<Utc>) -> usize {
        let mut rows = [
            t.second() as usize,
            BASE[1] + t.minute() as usize,
            BASE[2] + t.hour() as usize,
            BASE[3] + t.day() as usize,
            BASE[4] + t.month() as usize,
            BASE[5] + t.weekday().num_days_from_sunday() as usize,
            0,
        ];
        rows[6] = if self.years {
            BASE[6]
                + if (2000..=2100).contains(&t.year()) {
                    (t.year() - 2000) as usize
                } else {
                    101
                }
        } else {
            rows[0]
        };
        (self.kernel)(&self.words, self.stride, &rows.map(|r| r * self.stride))
    }
}
