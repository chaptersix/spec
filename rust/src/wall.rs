use crate::Zone;
use chrono::{DateTime, NaiveDateTime, Utc};

pub(crate) fn load_zone(name: &str) -> Result<Zone, String> {
    if name.is_empty()
        || name == "Local"
        || name.starts_with("right/")
        || name.starts_with("posix/")
    {
        return Err("unsupported timezone".into());
    }
    Zone::load(name, "")
}

// Enumerate all actual offsets and require a round trip at the candidate
// instant. The ordering here is UTC, independent of DST designations.
pub(crate) fn bounds(label: i64, zone: &Zone) -> Result<Option<(i64, i64)>, String> {
    let mut pair: Option<(i64, i64)> = None;
    for &offset in &zone.offsets {
        let t = label - offset;
        if zone.offset(t)? == offset {
            pair = Some(match pair {
                None => (t, t),
                Some((lo, hi)) => (lo.min(t), hi.max(t)),
            });
        }
    }
    Ok(pair)
}

pub(crate) fn resolve_wall(
    wall: NaiveDateTime,
    zone: &Zone,
) -> Result<Option<DateTime<Utc>>, String> {
    bounds(wall.and_utc().timestamp(), zone)?
        .map(|(t, _)| crate::at(t))
        .transpose()
}
