use chrono::DateTime;
use serde_json::json;
use std::{env, fs, hint::black_box, time::Instant};
use temporal_schedule_spec::{fleet::Cache, timestamp, Plan};

mod checks;
const SEC: i64 = 1_000_000_000;
fn ns(t: &str) -> i64 {
    timestamp(t).unwrap().timestamp_nanos_opt().unwrap()
}
#[repr(C)]
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
struct Event {
    nominal: i64,
    actual: i64,
    warning: u8,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
struct Owner {
    cursor: i64,
    revision: usize,
    seed: [u8; 8],
}
struct Query<'a, 'p> {
    cache: &'a mut Cache<'p>,
    seed: &'a str,
}

impl Query<'_, '_> {
    fn seek(&mut self, after: i64) -> Result<Option<Event>, ()> {
        let row = self
            .cache
            .seek(DateTime::from_timestamp_nanos(after), self.seed)
            .map_err(|_| ())?;
        Ok(row.map(|e| Event {
            nominal: e.nominal.timestamp_nanos_opt().unwrap(),
            actual: e.next.timestamp_nanos_opt().unwrap(),
            warning: e.compute_limit_warning as u8,
        }))
    }
}
#[no_mangle]
extern "C" fn seek_event(q: &mut Query, after: i64, out: *mut Event) -> i32 {
    match q.seek(after) {
        Ok(Some(e)) => {
            unsafe { out.write(e) };
            1
        }
        Ok(None) => 0,
        Err(_) => -1,
    }
}
unsafe extern "C" {
    fn zig_page(
        ctx: *mut std::ffi::c_void,
        cursor: &mut i64,
        bound: i64,
        preview: bool,
        jitter: i64,
        out: *mut Event,
        count: usize,
    ) -> i32;
    fn zig_update(revision: &mut usize, cursor: &mut i64, next: usize, effective: i64);
}
impl Owner {
    fn update(&mut self, zig: bool, next: usize, effective: i64) {
        if zig {
            unsafe { zig_update(&mut self.revision, &mut self.cursor, next, effective) }
        } else if next != self.revision {
            self.revision = next;
            self.cursor = self.cursor.max(effective);
        }
    }
    fn page(
        &mut self,
        plans: &mut [Cache],
        zig: bool,
        preview: bool,
        bound: i64,
        out: &mut [Event],
    ) -> Result<usize, ()> {
        let mut q = Query {
            cache: &mut plans[self.revision],
            seed: std::str::from_utf8(&self.seed)
                .unwrap()
                .trim_end_matches('\0'),
        };
        let jitter = q.cache.jitter_ms().saturating_mul(1_000_000);
        if zig {
            // Zig borrows the context synchronously and writes at most out.len() events.
            let n = unsafe {
                zig_page(
                    std::ptr::from_mut(&mut q).cast(),
                    &mut self.cursor,
                    bound,
                    preview,
                    jitter,
                    out.as_mut_ptr(),
                    out.len(),
                )
            };
            return n.try_into().map_err(|_| ());
        }
        // Within a page continue from nominal, as the native iterator does.
        let mut after = if preview {
            self.cursor.max(bound.saturating_sub(jitter))
        } else {
            self.cursor
        };
        let mut n = 0;
        while n < out.len() {
            let Some(e) = q.seek(after)? else { break };
            if !preview && e.actual > bound {
                break;
            }
            after = e.nominal;
            if preview && e.actual <= bound {
                continue;
            }
            out[n] = e;
            n += 1;
        }
        if !preview && n > 0 {
            self.cursor = out[n - 1].actual
        }
        Ok(n)
    }
}

fn fixture(case: &str, variant: usize) -> String {
    let m = variant % 60;
    let s = variant / 60 % 60;
    let union: Vec<_> = (0..32)
        .map(|i| {
            // Both copies of 01:30 survive the New York fold. 01:31 is
            // excluded, but still caps jitter on the preceding candidate.
            if i == 0 {
                return "0 30,31 1 * * * *".to_string();
            }
            format!(
                "{} {} {} * * {} *",
                (s + i) % 60,
                (m + i * 7) % 60,
                (i + variant / 3600) % 24,
                i % 7
            )
        })
        .collect();
    let excludes: Vec<_> = (0..64)
        .map(|i| match i {
            0 => json!({"second":"0","minute":"31","hour":"1"}),
            1 => json!({"second":"0-9","minute":"0","hour":"*"}),
            _ => json!({"second":format!("{}",i%60),"minute":format!("{}",i%11),"hour":"*"}),
        })
        .collect();
    match case {
        "utc"=>json!({"cronString":[format!("{s} {m} 9 * * 1-5 *")]}),
        "gap"|"fold"=>json!({"cronString":[format!("{s} {m} 1,2 * * * *")],"timezoneName":"America/New_York"}),
        "jitter"=>json!({"interval":[{"interval":"60s","phase":format!("{}s",m)}],"jitter":"17s"}),
        "exclude"=>json!({"cronString":[format!("* * * * * * * # {variant}")],"excludeCalendar":excludes}),
        "union"=>json!({"cronString":union}),
        "mixed"=>json!({"cronString":union,"timezoneName":"America/New_York","excludeCalendar":excludes,"jitter":"90s"}),
        _=>panic!()
    }.to_string()
}
fn peak() -> usize {
    fn read(file: &str, key: &str) -> usize {
        let s = fs::read_to_string(file).unwrap();
        s.lines()
            .find(|l| l.starts_with(key))
            .unwrap()
            .split_whitespace()
            .nth(1)
            .unwrap()
            .parse()
            .unwrap()
    }
    read("/proc/self/status", "VmHWM:").max(read("/proc/self/smaps_rollup", "Rss:"))
}
fn main() {
    let args: Vec<_> = env::args().collect();
    if args[1] == "check" {
        checks::run();
        return;
    }
    let engine = &args[1];
    let case = &args[2];
    let n = args[3].parse::<usize>().unwrap();
    let variants = args[4].parse::<usize>().unwrap();
    let zig = engine == "zig";
    let slots = if engine == "base" { 0 } else { 4 };
    let start = Instant::now();
    let sources: Vec<_> = (0..variants).map(|i| fixture(case, i)).collect();
    let compiled: Vec<_> = sources.iter().map(|s| Plan::compile(s).unwrap()).collect();
    let mut plans: Vec<_> = compiled.iter().map(|p| Cache::new(p, slots)).collect();
    let base = ns(if case == "gap" {
        "2026-03-08T05:59:59Z"
    } else {
        "2026-11-01T04:59:59Z"
    });
    let mut owners: Vec<_> = (0..n)
        .map(|i| Owner {
            revision: i % variants,
            cursor: base,
            seed: format!("{i:08x}").as_bytes().try_into().unwrap(),
        })
        .collect();
    let setup = start.elapsed().as_nanos();
    for pass in 0..args.get(5).map_or(6, |v| v.parse().unwrap()) {
        let now = Instant::now();
        let mut sum = 0u64;
        for owner in &mut owners {
            let mut out = [Event::default(); 2];
            let before = *owner;
            let mut page = |o: &mut Owner, preview, bound| {
                let k = o.page(&mut plans, zig, preview, bound, &mut out).unwrap();
                for e in &out[..k] {
                    sum = sum.wrapping_mul(1000000007).rotate_left(7)
                        ^ e.nominal as u64
                        ^ (e.actual as u64).rotate_left(21)
                        ^ e.warning as u64;
                }
                out[0].actual
            };
            let end = page(owner, true, owner.cursor);
            owner.update(zig, owner.revision, end);
            page(owner, false, end);
            *owner = black_box(before); // abort and restore
            page(owner, false, end); // retry with inclusive boundary
            if pass == 2 || args.len() > 5 {
                owner.update(zig, (owner.revision + 1) % variants, end + SEC);
            }
            sum = sum.wrapping_add(owner.cursor as u64);
        }
        let elapsed = now.elapsed().as_nanos();
        black_box(&owners);
        println!(
            "{engine},{case},{n},{variants},{pass},{setup},{elapsed},{sum},{}",
            peak()
        );
    }
}
