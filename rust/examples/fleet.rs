// Linux fleet experiment. Box each cached plan so evicting it releases its slot payload.
mod support;
use std::{fs, hint::black_box, io, time::Instant};
use temporal_schedule_spec::{timestamp, Plan};

fn snapshot(stage: &str) {
    let live = support::accounting::read().2;
    let stats = fs::read_to_string("/proc/self/smaps_rollup").unwrap();
    let rss = stats
        .lines()
        .find(|s| s.starts_with("Rss:"))
        .unwrap()
        .split_whitespace()
        .nth(1)
        .unwrap();
    println!("{stage},{rss},{live},,,");
}
fn main() {
    snapshot("empty");
    let inputs: Vec<_> = io::stdin().lines().map(Result::unwrap).collect();
    let mut plans: Vec<Option<Box<Plan>>> = (0..inputs.len()).map(|_| None).collect();
    snapshot("inputs");
    let after = timestamp("2026-01-01T00:00:00Z").unwrap();
    for phase in ["cold", "warm", "half", "refill"] {
        if phase == "half" {
            for slot in plans.iter_mut().step_by(2) {
                *slot = None;
            }
        } else {
            let start = Instant::now();
            let mut checksum = 0i64;
            for (slot, input) in plans.iter_mut().zip(&inputs) {
                let plan = slot.get_or_insert_with(|| Box::new(Plan::compile(input).unwrap()));
                let row = plan
                    .occurrences(after, "namespace-schedule")
                    .next()
                    .unwrap()
                    .unwrap();
                checksum += row.next.timestamp();
            }
            println!("pass,{phase},{},{checksum},,", start.elapsed().as_nanos());
        }
        snapshot(phase);
    }
    black_box(&plans);
}
