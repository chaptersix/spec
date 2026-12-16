//! All kernels run inside the same Rust ScheduleSpec evaluator.
use std::{arch::x86_64::*, env, fs, hint::black_box, time::Instant};
use temporal_schedule_spec::{timestamp, Plan};
#[path = "../../rust/examples/support/mod.rs"]
mod support;
use support::accounting;

unsafe extern "C" {
    fn zig_scalar(p: *const u64, n: usize, offsets: *const usize) -> usize;
    fn zig_vector(p: *const u64, n: usize, offsets: *const usize) -> usize;
}

// Called only from Index::first. Each offset starts a complete n-word row.
// Vector modes have n divisible by four. The CPU check precedes construction.
fn scalar(w: &[u64], n: usize, offsets: &[usize; 7]) -> usize {
    let rows = offsets.map(|o| w[o..].as_ptr());
    for i in 0..n {
        // SAFETY: all seven rows contain n words.
        let bits = unsafe { rows.map(|p| *p.add(i)) };
        let found = bits.into_iter().fold(u64::MAX, |a, b| a & b);
        if found != 0 {
            return i * 64 + found.trailing_zeros() as usize;
        }
    }
    n * 64
}

#[target_feature(enable = "avx2")]
unsafe fn avx2(w: &[u64], n: usize, offsets: &[usize; 7]) -> usize {
    let rows = offsets.map(|o| w[o..].as_ptr());
    for i in (0..n).step_by(4) {
        let bits = rows.map(|p| _mm256_loadu_si256(p.add(i).cast()));
        let found = bits
            .into_iter()
            .reduce(|a, b| _mm256_and_si256(a, b))
            .unwrap();
        if _mm256_testz_si256(found, found) == 0 {
            let mut lanes = [0u64; 4];
            _mm256_storeu_si256(lanes.as_mut_ptr().cast(), found);
            for (j, mask) in lanes.into_iter().enumerate() {
                if mask != 0 {
                    return (i + j) * 64 + mask.trailing_zeros() as usize;
                }
            }
        }
    }
    n * 64
}

fn compile<'a>(raw: &'a str, mode: &str) -> Plan<'a> {
    let mut plan = Plan::compile(raw).unwrap();
    match mode {
        "scan" => (),
        "scalar" => plan.index_exclusions(false, scalar),
        "padded" => plan.index_exclusions(true, scalar),
        "avx2" => plan.index_exclusions(true, |w, n, r| unsafe { avx2(w, n, r) }),
        "zig" => plan.index_exclusions(false, |w, n, r| unsafe {
            zig_scalar(w.as_ptr(), n, r.as_ptr())
        }),
        "vector" => plan.index_exclusions(true, |w, n, r| unsafe {
            zig_vector(w.as_ptr(), n, r.as_ptr())
        }),
        _ => panic!("unknown mode"),
    }
    plan
}

fn time(label: &str, mut f: impl FnMut()) {
    f();
    let before = accounting::read();
    let now = Instant::now();
    let mut count = 0;
    let group = if label == "seek" { 128 } else { 1 };
    loop {
        for _ in 0..group {
            f();
        }
        count += group;
        if count >= 3 && (cfg!(feature = "measure-alloc") || now.elapsed().as_millis() >= 50) {
            break;
        }
    }
    let ns = now.elapsed().as_nanos();
    let after = accounting::read();
    println!(
        "{label} {:.3} {} {}",
        ns as f64 / count as f64,
        (after.0 - before.0) / count,
        (after.1 - before.1) / count
    );
}

fn main() {
    assert!(
        is_x86_feature_detected!("avx2"),
        "SIMD experiment requires AVX2"
    );
    let args: Vec<_> = env::args().collect();
    let raw = fs::read_to_string(&args[1]).unwrap();
    let after = timestamp(&args[2]).unwrap();
    let mode = &args[3];
    let initial = accounting::read().2;
    let plan = compile(&raw, mode);
    let live =
        accounting::read().2 - initial + size_of_val(&plan) + raw.len() + size_of::<String>();
    if args.len() > 4 {
        println!(
            "{}",
            serde_json::to_string(&plan.preview(after, "benchmark-seed", 100).unwrap()).unwrap()
        );
        return;
    }
    println!("retained {live}");
    time("compile", || {
        black_box(compile(black_box(&raw), mode));
    });
    time("seek", || {
        let mut it = black_box(&plan).occurrences(black_box(after), "benchmark-seed");
        black_box(it.next().unwrap().unwrap());
    });
}

#[test]
fn first_rule_across_lanes() {
    assert!(is_x86_feature_detected!("avx2"));
    // Include an unaligned starting address and two full vector groups.
    let n = 8;
    let offsets = [6, 0, 3, 2, 1, 5, 4].map(|row| row * n + 1);
    let mut words = vec![u64::MAX; 1 + 7 * n];
    for offset in offsets {
        for first in 0..=64 * n {
            // Every rule from first onward matches. Each row in turn
            // rules out earlier candidates, including the no-match case.
            for (i, word) in words[offset..offset + n].iter_mut().enumerate() {
                *word = u64::MAX
                    .checked_shl(first.saturating_sub(i * 64) as u32)
                    .unwrap_or(0);
            }
            assert_eq!(scalar(&words, n, &offsets), first);
            unsafe {
                assert_eq!(avx2(&words, n, &offsets), first);
                assert_eq!(zig_scalar(words.as_ptr(), n, offsets.as_ptr()), first);
                assert_eq!(zig_vector(words.as_ptr(), n, offsets.as_ptr()), first);
            }
        }
        words[offset..offset + n].fill(u64::MAX);
    }
}
