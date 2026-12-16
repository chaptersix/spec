// Build the counting variant separately to avoid charging atomic counters to timing.
use std::{env, fs, hint::black_box, time::Instant};
use temporal_schedule_spec::{timestamp, Plan};
mod support;
use support::accounting;
fn measure(name: &str, mut f: impl FnMut()) {
    f();
    let a = accounting::read();
    let start = Instant::now();
    let mut n = 0;
    while n < 3 || (!cfg!(feature = "measure-alloc") && start.elapsed().as_millis() < 60) {
        f();
        n += 1
    }
    let elapsed = start.elapsed().as_nanos() as usize;
    let b = accounting::read();
    println!(
        "{} {} {} {}",
        name,
        elapsed / n,
        (b.0 - a.0) / n,
        (b.1 - a.1) / n
    )
}
fn main() {
    let args: Vec<_> = env::args().collect();
    let raw = fs::read_to_string(&args[1]).unwrap();
    let after = timestamp(&args[2]).unwrap();
    let d = Plan::compile(&raw).unwrap();
    let batch = |n| d.preview(after, "benchmark-seed", n).unwrap();
    if args.len() > 3 {
        println!("{}", serde_json::to_string(&batch(100)).unwrap());
        return;
    }
    measure("compile", || {
        black_box(Plan::compile(black_box(&raw)).unwrap());
    });
    measure("one", || {
        black_box(batch(1));
    });
    measure("batch", || {
        black_box(batch(100));
    });
    for (name, count) in [("numeric", 1), ("stream", 100)] {
        measure(name, || {
            let mut iter = d.occurrences(after, "benchmark-seed");
            for _ in 0..count {
                black_box(iter.next().expect("incomplete batch").unwrap());
            }
        });
    }
    if cfg!(feature = "measure-alloc") {
        let n = 512;
        let a = accounting::read().2;
        let mut inputs = Vec::with_capacity(n);
        let mut held = Vec::with_capacity(n);
        inputs.extend((0..n).map(|_| raw.clone()));
        held.extend(inputs.iter().map(|s| Plan::compile(s).unwrap()));
        let b = accounting::read().2;
        black_box(&held);
        println!("retained {}", (b - a) / n);
    }
}
