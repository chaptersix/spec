// Single-query companion to checks/measure_recurrence.py.
use std::{env, hint::black_box, time::Instant};
use temporal_schedule_spec::{recurrence, timestamp, FoldPolicy, GapPolicy, Plan};
mod support;
use support::accounting;

fn main() {
    let args: Vec<_> = env::args().collect();
    let mode = args[1].as_str();
    let raw = args[2].as_str();
    let after = timestamp(&args[3]).unwrap();
    let want = timestamp(&args[4]).unwrap();
    if mode == "rrule" {
        let compile = || recurrence::Plan::compile(black_box(raw)).unwrap();
        if args.get(5).is_some_and(|arg| arg == "--work") {
            return work(compile, |p| p.next_after(after).unwrap().unwrap(), want);
        }
        let p = compile();
        let next = || p.preview(black_box(after), 1).unwrap()[0];
        assert_eq!(next(), want);
        measure("compile", compile);
        measure("next", next);
        let single = || p.next_after(black_box(after)).unwrap().unwrap();
        assert_eq!(single(), want);
        measure("single", single);
        measure("compile_and_next", || {
            compile().preview(black_box(after), 1).unwrap()[0]
        });
        return;
    }
    let compile = || match mode {
        "default" => Plan::compile(black_box(raw)).unwrap(),
        "shift" => {
            Plan::compile_with_dst(black_box(raw), FoldPolicy::Both, GapPolicy::ShiftForward)
                .unwrap()
        }
        _ => panic!("unknown mode"),
    };
    if args.get(5).is_some_and(|arg| arg == "--work") {
        return work(
            compile,
            |p| p.occurrences(after, "").next().unwrap().unwrap().next,
            want,
        );
    }
    let p = compile();
    let next = || {
        p.occurrences(black_box(after), "")
            .next()
            .unwrap()
            .unwrap()
            .next
    };
    assert_eq!(next(), want);
    measure("compile", compile);
    measure("next", next);
}

fn measure<T>(op: &str, f: impl Fn() -> T) {
    black_box(f());
    let a = accounting::read();
    let start = Instant::now();
    let mut n = 0;
    while n < 3 || (!cfg!(feature = "measure-alloc") && start.elapsed().as_millis() < 60) {
        black_box(f());
        n += 1;
    }
    let ns = start.elapsed().as_nanos() as usize;
    let b = accounting::read();
    println!("{} {} {} {}", op, ns / n, (b.0 - a.0) / n, (b.1 - a.1) / n);
}

fn work<T, R: Eq + std::fmt::Debug>(compile: impl Fn() -> T, next: impl Fn(&T) -> R, want: R) {
    measure("compile", &compile);
    let n = 128;
    let before = accounting::read().2;
    let plans: Vec<_> = (0..n).map(|_| compile()).collect();
    let a = accounting::read();
    let start = Instant::now();
    for plan in &plans {
        assert_eq!(next(plan), want);
    }
    let elapsed = start.elapsed().as_nanos() as usize;
    let b = accounting::read();
    println!(
        "first {} {} {}",
        elapsed / n,
        (b.0 - a.0) / n,
        (b.1 - a.1) / n
    );
    println!("retained {}", (b.2 - before) / n);
    measure("warm", || next(black_box(&plans[0])));
}
