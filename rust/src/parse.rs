use super::Result;
use serde::{Deserialize, Deserializer};

// Protobuf JSON treats a null field as absent. Keep null array elements
// invalid and let Serde retain duplicate and unknown field diagnostics.
fn default_if_null<'de, T: Deserialize<'de> + Default, D: Deserializer<'de>>(
    deserializer: D,
) -> std::result::Result<T, D::Error> {
    Ok(Option::<T>::deserialize(deserializer)?.unwrap_or_default())
}

#[derive(Deserialize, Default)]
#[serde(default, rename_all = "camelCase", deny_unknown_fields)]
pub struct Spec {
    #[serde(alias = "structured_calendar")]
    #[serde(deserialize_with = "default_if_null")]
    pub structured_calendar: Vec<Fields<Vec<Range>>>,
    #[serde(deserialize_with = "default_if_null")]
    pub calendar: Vec<Fields<String>>,
    #[serde(alias = "cron_string")]
    #[serde(deserialize_with = "default_if_null")]
    pub cron_string: Vec<String>,
    #[serde(deserialize_with = "default_if_null")]
    pub interval: Vec<Interval>,
    #[serde(alias = "exclude_calendar")]
    #[serde(deserialize_with = "default_if_null")]
    pub exclude_calendar: Vec<Fields<String>>,
    #[serde(alias = "exclude_structured_calendar")]
    #[serde(deserialize_with = "default_if_null")]
    pub exclude_structured_calendar: Vec<Fields<Vec<Range>>>,
    #[serde(alias = "timezone_name")]
    #[serde(deserialize_with = "default_if_null")]
    pub timezone_name: String,
    #[serde(alias = "timezone_data")]
    #[serde(deserialize_with = "default_if_null")]
    pub timezone_data: String,
    #[serde(alias = "start_time")]
    pub start_time: Option<String>,
    #[serde(alias = "end_time")]
    pub end_time: Option<String>,
    pub jitter: Option<String>,
}

#[derive(Deserialize, Default)]
#[serde(default, deny_unknown_fields)]
pub struct Interval {
    #[serde(deserialize_with = "default_if_null")]
    pub interval: String,
    pub phase: Option<String>,
}

#[derive(Deserialize, Default)]
#[serde(default, deny_unknown_fields)]
pub struct Range {
    #[serde(deserialize_with = "default_if_null")]
    start: i32,
    #[serde(deserialize_with = "default_if_null")]
    end: i32,
    #[serde(deserialize_with = "default_if_null")]
    step: i32,
}

#[derive(Deserialize, Default)]
#[serde(default, rename_all = "camelCase", deny_unknown_fields)]
#[serde(bound(deserialize = "T: Deserialize<'de> + Default"))]
pub struct Fields<T: Default> {
    #[serde(deserialize_with = "default_if_null")]
    second: T,
    #[serde(deserialize_with = "default_if_null")]
    minute: T,
    #[serde(deserialize_with = "default_if_null")]
    hour: T,
    #[serde(alias = "day_of_month")]
    #[serde(deserialize_with = "default_if_null")]
    day_of_month: T,
    #[serde(deserialize_with = "default_if_null")]
    month: T,
    #[serde(alias = "day_of_week")]
    #[serde(deserialize_with = "default_if_null")]
    day_of_week: T,
    #[serde(deserialize_with = "default_if_null")]
    year: T,
    #[serde(deserialize_with = "default_if_null")]
    comment: String,
}

const BOUNDS: [(i32, i32); 7] = [
    (0, 59),
    (0, 59),
    (0, 23),
    (1, 31),
    (1, 12),
    (0, 6),
    (2000, 2100),
];
const NAMES: [&str; 7] = [
    "second",
    "minute",
    "hour",
    "dayOfMonth",
    "month",
    "dayOfWeek",
    "year",
];
const MONTHS: [&str; 12] = [
    "january",
    "february",
    "march",
    "april",
    "may",
    "june",
    "july",
    "august",
    "september",
    "october",
    "november",
    "december",
];
const DAYS: [&str; 7] = [
    "sunday",
    "monday",
    "tuesday",
    "wednesday",
    "thursday",
    "friday",
    "saturday",
];

pub struct Calendar {
    pub masks: [u64; 6],
    pub years: Option<u128>,
}
impl Calendar {
    pub fn year(&self, y: i32) -> bool {
        self.years
            .is_none_or(|bits| (2000..=2100).contains(&y) && bits & (1 << (y - 2000)) != 0)
    }
    pub fn has(&self, i: usize, v: u32) -> bool {
        self.masks[i] & (1 << v) != 0
    }
}

impl<T: Default> Fields<T> {
    fn fields(&self) -> [&T; 7] {
        [
            &self.second,
            &self.minute,
            &self.hour,
            &self.day_of_month,
            &self.month,
            &self.day_of_week,
            &self.year,
        ]
    }
    fn compile_with(&self, parse: impl Fn(usize, &T) -> Result<Option<u128>>) -> Result<Calendar> {
        if self.comment.len() > 200 {
            return Err("comment too long".into());
        }
        let mut out = Calendar {
            masks: [0; 6],
            years: None,
        };
        for (i, x) in self.fields().into_iter().enumerate() {
            let bits = parse(i, x).map_err(|e| format!("{}: {e}", NAMES[i]))?;
            if i == 6 {
                out.years = bits
            } else {
                out.masks[i] = bits.ok_or("missing range")? as u64;
            }
        }
        if !out.possible() {
            return Err("no possible civil date".into());
        }
        Ok(out)
    }
}
fn mask(i: usize, a: i32, b: i32, step: i32, text: bool) -> Result<u128> {
    let (lo, mut hi) = BOUNDS[i];
    if i == 5 && text {
        hi = 7
    }
    if a < lo || b > hi || b < a || step < 1 {
        return Err("invalid range or step".into());
    }
    let mut result = 0u128;
    for x in (a..=b).step_by(step as usize) {
        let v = match i {
            6 => x - 2000,
            5 if x == 7 => 0,
            _ => x,
        };
        result |= 1u128 << v;
    }
    Ok(result)
}
impl Fields<Vec<Range>> {
    pub fn compile(&self) -> Result<Calendar> {
        self.compile_with(|i, x| {
            if x.is_empty() {
                return if i == 6 {
                    Ok(None)
                } else {
                    Err("missing range".into())
                };
            }
            let mut bits = 0;
            for r in x {
                bits |= mask(
                    i,
                    r.start,
                    if r.end == 0 { r.start } else { r.end },
                    if r.step == 0 { 1 } else { r.step },
                    false,
                )?;
            }
            Ok(Some(bits))
        })
    }
}
fn number(i: usize, s: &str) -> Result<i32> {
    let key = s.to_ascii_lowercase();
    if i == 4 && key.len() >= 3 {
        if let Some(p) = MONTHS.iter().position(|n| n.starts_with(&key)) {
            return Ok(p as i32 + 1);
        }
    }
    if i == 5 && key.len() >= 2 {
        if let Some(p) = DAYS.iter().position(|n| n.starts_with(&key)) {
            return Ok(p as i32);
        }
    }
    s.parse().map_err(|_| "invalid number".into())
}
impl Fields<String> {
    pub fn compile(&self) -> Result<Calendar> {
        self.compile_with(|i, x| {
            let mut x = x.trim();
            if x.is_empty() {
                x = if i < 3 { "0" } else { "*" }
            }
            if x == "*" && i == 6 {
                return Ok(None);
            }
            let (lo, mut hi) = BOUNDS[i];
            if i == 5 {
                hi = 7
            }
            let mut bits = 0;
            for part in x.split(',') {
                let (range, step) = match part.split_once('/') {
                    Some((r, s)) => (r, s.parse::<i32>().map_err(|_| "bad step")?),
                    None => (part, 1),
                };
                let (a, b) = if range == "*" {
                    (lo, hi)
                } else if let Some((a, b)) = range.split_once('-') {
                    (number(i, a)?, number(i, b)?)
                } else {
                    let a = number(i, range)?;
                    (a, if part.contains('/') { hi } else { a })
                };
                bits |= mask(i, a, b, step, true)?;
            }
            Ok(Some(bits))
        })
    }
}

// Protobuf JSON durations use seconds. Cron @every also accepts compound units.
pub fn duration(text: &str, cron: bool) -> Result<i64> {
    let mut rest = if cron {
        text.strip_prefix('+').unwrap_or(text)
    } else {
        text
    };
    if cron && rest == "0" {
        return Ok(0);
    }
    let mut total = 0i128;
    if rest.is_empty() {
        return Err("empty duration".into());
    }
    while !rest.is_empty() {
        let i = rest
            .find(|c: char| !c.is_ascii_digit() && c != '.')
            .ok_or("missing duration unit")?;
        let (numeric, tail) = rest.split_at(i);
        let (whole, frac) = numeric.split_once('.').unwrap_or((numeric, ""));
        if whole.is_empty() && frac.is_empty()
            || !frac.bytes().all(|x| x.is_ascii_digit())
            || (!cron && frac.len() > 9)
        {
            return Err("bad fraction".into());
        }
        let n = if whole.is_empty() {
            0
        } else {
            whole.parse::<i64>().map_err(|_| "invalid duration")?
        };
        let (unit, scale) = [
            ("ns", 1i128),
            ("us", 1000),
            ("µs", 1000),
            ("μs", 1000),
            ("ms", 1000000),
            ("s", 1000000000),
            ("m", 60_000_000_000),
            ("h", 3_600_000_000_000),
            ("d", 86_400_000_000_000),
        ]
        .into_iter()
        .find(|(u, _)| tail.starts_with(u))
        .ok_or("unsupported unit")?;
        rest = &tail[unit.len()..];
        if !cron && (unit != "s" || !rest.is_empty()) {
            return Err("expected seconds".into());
        }
        let nanos = if cron {
            // Match Go's time.ParseDuration fractional accumulation. Consume
            // all digits but stop growing the mantissa before overflow.
            let mut value = 0u64;
            let mut divisor = 1.0;
            for digit in frac.bytes() {
                if value > i64::MAX as u64 / 10 {
                    break;
                }
                let next = value * 10 + u64::from(digit - b'0');
                if next > 1 << 63 {
                    break;
                }
                value = next;
                divisor *= 10.0;
            }
            (value as f64 * (scale as f64 / divisor)) as i128
        } else {
            frac.parse::<i128>().unwrap_or(0) * scale / 10i128.pow(frac.len() as u32)
        };
        total += n as i128 * scale + nanos;
        if total > i64::MAX as i128 {
            return Err("duration out of range".into());
        }
    }
    Ok(total as i64)
}
pub fn interval(x: &str, p: Option<&str>, cron: bool) -> Result<(i64, i64)> {
    let d = duration(x, cron)?;
    let p = p.map(|s| duration(s, cron)).transpose()?.unwrap_or(0);
    if d < 1_000_000_000 || p >= d {
        return Err("invalid interval or phase".into());
    }
    Ok((d / 1_000_000_000, p / 1_000_000_000))
}
pub enum Rule {
    Calendar(Calendar),
    Interval((i64, i64)),
}
pub fn cron(input: &str, portable: bool) -> Result<(&str, Rule)> {
    let mut x = input.trim();
    let mut zone = "";
    if x.starts_with("TZ=") || x.starts_with("CRON_TZ=") {
        let (prefix, rem) = x.split_once(' ').ok_or("missing cron fields")?;
        zone = prefix.split_once('=').ok_or("bad timezone")?.1;
        if portable && zone.is_empty() {
            return Err("missing timezone name".into());
        }
        x = rem;
    }
    let (body, comment) = x.split_once('#').unwrap_or((x, ""));
    let body = body.trim();
    if let Some(e) = body.strip_prefix("@every ") {
        let (d, p) = e.split_once('/').map_or((e, None), |(d, p)| (d, Some(p)));
        return Ok((
            if portable { zone } else { "" },
            Rule::Interval(interval(d, p.filter(|s| !s.is_empty()), true)?),
        ));
    }
    let body = match body {
        "@yearly" | "@annually" => "0 0 1 1 *",
        "@monthly" => "0 0 1 * *",
        "@weekly" => "0 0 * * 0",
        "@daily" | "@midnight" => "0 0 * * *",
        "@hourly" => "0 * * * *",
        _ => body,
    };
    let f: Vec<_> = body.split_whitespace().take(8).collect();
    if !(5..=7).contains(&f.len()) {
        return Err("expected five to seven fields".into());
    }
    let i = usize::from(f.len() == 7);
    let c = Fields {
        second: if i == 1 { f[0] } else { "0" }.to_owned(),
        minute: f[i].into(),
        hour: f[i + 1].into(),
        day_of_month: f[i + 2].into(),
        month: f[i + 3].into(),
        day_of_week: f[i + 4].into(),
        year: f.get(i + 5).unwrap_or(&"*").to_string(),
        comment: comment.trim().into(),
    };
    Ok((zone, Rule::Calendar(c.compile()?)))
}
