use std::{env, fs, hint::black_box, time::Instant};
use temporal_schedule_spec::{timestamp, Plan};
const WEEK: i64 = 604800;
type Source = [u8; 56];

#[repr(C)]
#[derive(Clone, Copy)]
struct Planner {
    cursor: i64,
    phase: u32,
}
unsafe extern "C" {
    fn compile_weekly(s: &Source) -> u32;
    fn advance_weekly(p: *mut Planner, n: usize) -> u64;
}

fn source(i: usize) -> Source {
    let t = i * 7919 % 604800;
    let json = format!(
        r#"{{"cronString":["{} {} {} * * {} *"],"timezoneName":"UTC"}}"#,
        t % 60,
        t / 60 % 60,
        t / 3600 % 24,
        t / 86400
    );
    let mut s = [b' '; 56];
    s[..json.len()].copy_from_slice(json.as_bytes());
    s
}
fn json(s: &Source) -> &str {
    std::str::from_utf8(s).unwrap()
}
fn compile(s: &Source, zig: bool) -> u32 {
    if zig {
        // SAFETY: fixed-size initialized record, borrowed only during the call.
        let phase = unsafe { compile_weekly(s) };
        assert!(phase < WEEK as u32);
        return phase;
    }
    let rule = json(s)
        .trim_end()
        .strip_prefix(r#"{"cronString":[""#)
        .unwrap()
        .strip_suffix(r#" *"],"timezoneName":"UTC"}"#)
        .unwrap();
    let mut fields = rule.split(' ');
    let mut phase = 0;
    for (scale, limit) in [(1, 60), (60, 60), (3600, 24), (0, 0), (0, 0), (86400, 7)] {
        let field = fields.next().unwrap();
        if scale == 0 {
            assert_eq!(field, "*");
            continue;
        }
        let n = field.parse::<u32>().unwrap();
        assert!(n < limit);
        phase += n * scale;
    }
    assert!(fields.next().is_none());
    phase
}
fn advance(plans: &mut [Planner], zig: bool) -> u64 {
    if zig {
        // SAFETY: repr(C) matches Zig extern struct, exclusive slice for the call.
        return unsafe { advance_weekly(plans.as_mut_ptr(), plans.len()) };
    }
    let mut sum = 0u64;
    for p in plans {
        let position = (p.cursor + 4 * 86400).rem_euclid(WEEK);
        let phase = i64::from(p.phase);
        p.cursor += if phase > position {
            phase - position
        } else {
            WEEK + phase - position
        };
        sum = sum.wrapping_add(p.cursor as u64);
    }
    sum
}
fn peak_kib() -> usize {
    fn read(path: &str, key: &str) -> usize {
        fs::read_to_string(path)
            .unwrap()
            .lines()
            .find(|s| s.starts_with(key))
            .unwrap()
            .split_whitespace()
            .nth(1)
            .unwrap()
            .parse()
            .unwrap()
    }
    read("/proc/self/smaps_rollup", "Rss:").max(read("/proc/self/status", "VmHWM:"))
}
fn main() {
    let args: Vec<_> = env::args().collect();
    let engine = args[1].as_str();
    let count = args[2].parse::<usize>().unwrap();
    let epoch = timestamp("2026-01-01T00:00:00Z").unwrap();
    let start = |i: usize| epoch.timestamp() + (i % 17) as i64;
    if engine == "check" {
        for i in 0..604800 {
            let s = source(i);
            let plan = Plan::compile(json(&s)).unwrap();
            let mut a = [Planner {
                cursor: start(i),
                phase: compile(&s, true),
            }];
            let mut b = [Planner {
                cursor: start(i),
                phase: compile(&s, false),
            }];
            let after = epoch + chrono::Duration::seconds(start(i) - epoch.timestamp());
            let mut oracle = plan.occurrences(after, "namespace-schedule");
            for _ in 0..3 {
                let expected = oracle.next().unwrap().unwrap().next.timestamp();
                assert_eq!(advance(&mut a, true), expected as u64);
                assert_eq!(advance(&mut b, false), expected as u64);
                assert_eq!((a[0].cursor, b[0].cursor), (expected, expected));
            }
        }
        return;
    }
    let inputs: Vec<_> = (0..count).map(source).collect();
    let mut general = Vec::new();
    let mut compact = Vec::new();
    let zig = engine == "zig";
    if engine == "general" {
        general.reserve_exact(count);
        for (i, s) in inputs.iter().enumerate() {
            general.push((Plan::compile(json(s)).unwrap(), start(i)));
        }
    } else {
        assert!(zig || engine == "rust");
        compact.reserve_exact(count);
        for (i, s) in inputs.iter().enumerate() {
            compact.push(Planner {
                cursor: start(i),
                phase: compile(s, zig),
            });
        }
    }
    for pass in 0..6 {
        let now = Instant::now();
        let sum = if engine == "general" {
            let mut sum = 0u64;
            for (plan, cursor) in &mut general {
                let after = chrono::DateTime::from_timestamp(*cursor, 0).unwrap();
                *cursor = plan
                    .occurrences(after, "namespace-schedule")
                    .next()
                    .unwrap()
                    .unwrap()
                    .next
                    .timestamp();
                sum = sum.wrapping_add(*cursor as u64);
            }
            sum
        } else {
            advance(&mut compact, zig)
        };
        let ns = now.elapsed().as_nanos();
        black_box((&inputs, &compact, &general));
        println!("{engine},{count},{pass},{ns},{sum},{}", peak_kib());
    }
}
