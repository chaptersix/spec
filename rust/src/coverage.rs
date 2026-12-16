use super::{Calendar, ALL_FIELDS};
use std::collections::HashMap;

// Only combine clocks with the same date predicate. The ordered matcher
// retains the original calendars, including their first-match precedence.
pub(super) fn full_days(rules: &[Calendar]) -> Vec<Calendar> {
    let mut days = Vec::new();
    let mut union = [0; 3];
    for c in rules.iter().filter(|c| c.masks[..3] != ALL_FIELDS[..3]) {
        for (field, mask) in union.iter_mut().zip(&c.masks) {
            *field |= mask;
        }
    }
    let mut groups = HashMap::new();
    for c in rules {
        if c.masks[..3] == ALL_FIELDS[..3] {
            days.push(Calendar {
                masks: c.masks,
                years: c.years,
            });
        } else if union == ALL_FIELDS[..3] {
            groups
                .entry((c.years, &c.masks[3..]))
                .or_insert_with(Vec::new)
                .push(c);
        }
    }
    for group in groups.values() {
        if group.len() < 2 || !covers_clock(group) {
            continue;
        }
        let mut masks = group[0].masks;
        masks[..3].copy_from_slice(&ALL_FIELDS[..3]);
        days.push(Calendar {
            masks,
            years: group[0].years,
        });
    }
    days
}

fn covers_clock(group: &[&Calendar]) -> bool {
    (0..24).all(|hour| {
        let mut seconds = [0u64; 60];
        for c in group {
            if !c.has(2, hour) {
                continue;
            }
            let mut minutes = c.masks[1];
            while minutes != 0 {
                seconds[minutes.trailing_zeros() as usize] |= c.masks[0];
                minutes &= minutes - 1;
            }
        }
        seconds.iter().all(|&s| s == ALL_FIELDS[0])
    })
}
