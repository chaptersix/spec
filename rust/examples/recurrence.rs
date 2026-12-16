use serde::Deserialize;
use serde_json::{json, value::RawValue};
use std::io::{self, BufRead};
use temporal_schedule_spec::{
    recurrence, timestamp, CompileError, CompileOptions, FoldPolicy, GapPolicy, Plan,
};

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct Request {
    after: String,
    count: usize,
    ical: Option<String>,
    spec: Option<Box<RawValue>>,
    fold: Option<String>,
    gap: Option<String>,
}
fn preview(line: &str, single: bool, portable_zones: bool) -> Result<Vec<String>, CompileError> {
    let invalid = CompileError::Invalid;
    let q: Request = serde_json::from_str(line).map_err(|e| invalid(e.to_string()))?;
    let after = timestamp(&q.after).map_err(invalid)?;
    if !(1..=100).contains(&q.count) {
        return Err(invalid("count must be 1..100".into()));
    }
    match (q.ical, q.spec, q.fold) {
        (Some(text), None, None) if q.gap.is_none() => {
            let p = recurrence::Plan::compile(&text).map_err(invalid)?;
            assert_eq!(p.source(), text);
            let rows = if single {
                let mut cursor = after;
                let mut rows = Vec::with_capacity(q.count);
                for _ in 0..q.count {
                    let Some(next) = p.next_after(cursor).map_err(invalid)? else {
                        break;
                    };
                    rows.push(next);
                    cursor = next;
                }
                rows
            } else {
                p.preview(after, q.count).map_err(invalid)?
            };
            if rows.is_empty() {
                return Err(CompileError::NoMatch);
            }
            Ok(rows
                .iter()
                .map(|t| t.format("%Y-%m-%dT%H:%M:%SZ").to_string())
                .collect())
        }
        (None, Some(raw), Some(mode)) => {
            let fold = match mode.as_str() {
                "both" => FoldPolicy::Both,
                "earlier" => FoldPolicy::Earlier,
                "later" => FoldPolicy::Later,
                "skip" => FoldPolicy::Skip,
                _ => return Err(invalid("unknown fold policy".into())),
            };
            let gap = match q.gap.as_deref().unwrap_or("skip") {
                "skip" => GapPolicy::Skip,
                "shift_forward" => GapPolicy::ShiftForward,
                "shift_backward" => GapPolicy::ShiftBackward,
                "next_valid" => GapPolicy::NextValid,
                _ => return Err(invalid("unknown gap policy".into())),
            };
            let p = Plan::compile_with_options(
                raw.get(),
                CompileOptions {
                    fold,
                    gap,
                    portable_zones,
                },
            )?;
            Ok(p.preview(after, "", q.count)?
                .into_iter()
                .map(|r| r.next)
                .collect())
        }
        _ => Err(invalid("provide ical or spec and fold".into())),
    }
}
fn main() -> io::Result<()> {
    let mut single = false;
    let mut portable = false;
    for flag in std::env::args().skip(1) {
        match flag.as_str() {
            "--single" => single = true,
            "--portable" => portable = true,
            _ => {
                return Err(io::Error::new(
                    io::ErrorKind::InvalidInput,
                    "expected --single or --portable",
                ))
            }
        }
    }
    for line in io::stdin().lock().lines() {
        let output = match preview(&line?, single, portable) {
            Ok(rows) => json!(rows),
            Err(e) => json!({"code":e.code(),"error":e.to_string()}),
        };
        println!("{output}");
    }
    Ok(())
}
