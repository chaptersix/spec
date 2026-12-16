# SIMD exclusion matching for one ScheduleSpec

12 December 2026 · [400 raw samples](simd.csv)

**Keep the existing Go index and Rust scan for the original 64-rule case.**
The Go evaluator already intersects 64 rules in one machine word. A full
seek took 1.548 µs in Go, 2.577 µs with the Rust scan and 2.959 µs with
the experimental Rust AVX2 matcher. Padding 64 rules to 256 bits increased
Rust's retained size from 7,210 to 13,530 bytes including the index.
Neither vector kernel earned its cost on this case.

## When the Rust scan slows down

**Keep Rust’s linear scan and Go’s existing index, which starts at eight
exclusions.** With zero exclusions Rust skips matching entirely. With
exclusions, the cost depends on how many candidates the evaluator visits
and how far it scans before finding the first matching rule.

At 64 rules, scanning and scalar indexing were effectively tied on a miss
(55.7 versus 55.5 ns). Scanning won with 32 consecutive late matches
(1.39 versus 1.51 µs). At 256 rules the index won both cases, saving
53 ns on a miss and 1.83 µs on repeated rejections. These samples leave
the crossover somewhere between the tested sizes for late matches.
They do not establish a universal threshold for building an index.

Even at 2,048 rules, a miss with cheap hour checks took 592.8 ns scanning,
69.8 ns indexed and 62.0 ns with AVX2. With 1,024 rules and 32 consecutive
late matches, those times were 11.27, 1.73 and 1.62 µs. All exclude compilation.

**Prioritize long rejection runs.** A scan can examine up to the number of
rules times the number of candidates visited. An index reduces work per
candidate but can still leave a long search. Assuming large exclusion sets
are uncommon, keep Rust indexing and SIMD experimental. Measure candidates
visited and rules examined independently, including small sets that reject
long stretches of time. Investigate skipping whole rejected ranges and
bounding total search work while preserving first-match order, nominal and
jittered times, and compute-limit warnings.

## Full numeric lookup

Median ns across five fresh processes per mode. Each operation creates an
iterator on an already compiled spec and asks for one result. No source
parsing, formatting, prior-result reuse or cross-schedule cache is timed.
Every unjittered seek allocated zero bytes. The jittered fold used 32
bytes in Go and 29 in the Rust driver, including when it called Zig.

| Case | Go scan | Go default | Rust scan | Rust scalar | Rust padded scalar | Rust AVX2 | Zig scalar | Zig vector |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| Original 64 | 29,089 | 1,548 | 2,577 | 2,904 | 2,917 | 2,959 | 2,860 | 2,897 |
| Miss 4 | 79.0 | 78.7 | 44.5 | 55.4 | 57.3 | 55.6 | 55.2 | 55.2 |
| Miss 64 | 861.4 | 40.3 | 55.7 | 55.5 | 57.2 | 55.6 | 54.9 | 55.3 |
| Miss 256 | 3,335 | 44.4 | 110.6 | 57.8 | 57.3 | 55.9 | 57.0 | 55.5 |
| Miss 1,024 | 13,313 | 61.0 | 342.8 | 63.1 | 63.3 | 59.0 | 63.0 | 57.9 |
| Miss 2,048 | 26,457 | 83.9 | 592.8 | 69.8 | 70.2 | 62.0 | 69.7 | 62.3 |
| Tail 64 | 21,712 | 812 | 1,389 | 1,508 | 1,510 | 1,519 | 1,485 | 1,492 |
| Tail 256 | 102,846 | 962 | 3,384 | 1,553 | 1,546 | 1,532 | 1,542 | 1,503 |
| Tail 1,024 | 430,127 | 1,501 | 11,274 | 1,730 | 1,752 | 1,617 | 1,735 | 1,604 |
| Fold 257 | 10,938 | 154.7 | 305.0 | 187.7 | 189.0 | 187.8 | 187.1 | 187.8 |

- **Original 64** uses [exclude64](../checks/measure.py) at midnight UTC.
  Minutes 1 through 63 are excluded. The first accepted time is 01:04.
- **Miss** accepts the first candidate. All exclusions are in a later hour.
  This makes early clock-field rejection cheap for the Rust scan.
- **Tail** puts 32 matching minutes at the end, then accepts minute 33.
- **Fold** uses New York, explicit years and 90 seconds of jitter. The timed
  query begins before the first 01:00. The correctness page crosses the fold.

For Miss 2,048, the five Rust scalar samples spanned 69.4–70.3 ns and AVX2
61.8–62.3 ns. Zig scalar spanned 69.2–70.2 ns and vector 62.1–62.8 ns.
Near ties of a few ns on a single host are weak evidence for deployment.

## Compilation and memory

Cells show median JSON compilation time in µs / estimated live bytes with
source. Building the index is included. Rust retains the original calendars
so the evaluator can inspect the first matching exclusion for day and year
skips. Zig uses those same Rust plans and allocation paths.

| Case | Go default | Rust scan | Rust scalar | Rust AVX2 |
|---|---:|---:|---:|---:|
| Original 64 | 75.0 / 22,554 | 16.8 / 7,210 | 20.7 / 8,826 | 20.7 / 13,530 |
| Miss 256 | 348.1 / 90,970 | 72.0 / 31,046 | 88.1 / 37,366 | 87.4 / 37,366 |
| Miss 2,048 | 3,149.4 / 750,123 | 565.5 / 247,236 | 700.6 / 297,460 | 696.2 / 297,460 |
| Tail 1,024 | 1,492.2 / 381,098 | 285.4 / 123,469 | 346.9 / 148,605 | 348.6 / 148,605 |
| Fold 257 | 432.5 / 119,866 | 99.7 / 55,260 | 137.9 / 67,228 | 138.6 / 74,380 |

For Miss 2,048, the AVX2 index adds about 131 µs of compilation and saves
531 ns per seek versus the scan. Dividing those differences gives about
247 identical seeks to recover the extra cost. Tail 1,024 takes about
seven. This estimate ignores memory pressure and assumes the same search
pattern repeats. The original 64-rule case has no measured break-even.

Go uses post-GC heap deltas across 128 cloned inputs. Rust counts requested
live allocations in a separate metered build and adds plan, string header
and source length. Rust memory samples are deterministic and reused for
each trial. The estimates exclude allocator overhead and shared data.
Compare changes within one runtime. These are per-plan costs, not RSS.

## Implementation and checks

- [Go](../exclusions.go) selects its index at eight rules. A temporary
  Go build overlay forces the original linear scan for the control.
- The optional [Rust index](../rust/src/exclusion_bench.rs) sets one bit
  per complete exclusion in each applicable field row. The seven-way AND
  preserves correlations between fields. With no explicit year predicate
  it reuses the seconds row in place of the year row. Otherwise there are
  101 explicit years plus an outside-range row for wildcards.
- [Rust](../experiments/simd/main.rs) and [Zig](../experiments/simd/intersect.zig)
  read the same rows. Scalar scans one word per step. AVX2 and Zig
  `@Vector(4, u64)` read four, with zero padding. Padded scalar controls for
  layout. All return the lowest matching bit, preserving rule order. The
  Zig measurements include the C call. Only the intersection is in Zig.
  All indexed variants use the same Rust evaluator and function pointer.
- The [driver](../experiments/simd/run.py) originally compared 27 pages of 100
  occurrences across eight modes, including nominal, actual and warning.
  The weekly UTC regression brings the current count to 28.
  Tests cover lane boundaries, pre-2000 dates, dense blackouts, year
  filtering, DST and jitter. The direct kernel test varies the first
  surviving bit through 512 positions plus exhaustion for each of seven
  rows. Default native checks and Rust all-feature tests passed.

## Reproduce

Linux x86-64, AMD Ryzen AI MAX+ 395, CPU 3, Go 1.27.4, Rust 1.98.1,
Zig 0.14.1. Run from the checkout root. Set ZIG to the binary path if
needed. The benchmark driver requires AVX2. No Zig dependency or index
is enabled in the default library. The runner rotates engine order,
alternates direction and times groups of 128 seeks for at least 50 ms.

```sh
bash experiments/simd/build.sh
python3 experiments/simd/run.py --check
taskset -c 3 python3 experiments/simd/run.py > build/simd.csv
python3 experiments/simd/summary.py < build/simd.csv
make native-check
cargo test --locked --manifest-path rust/Cargo.toml --all-features
```

Disassembly confirmed 256-bit AND and test instructions in both x86
vector kernels. The Zig kernel also cross-compiled to paired NEON loads
and vector ANDs. Native ARM hardware was unavailable, so there are no
ARM latency or correctness claims.

```sh
objdump -dC build/simd | grep -E 'vpand|vptest'
zig build-obj experiments/simd/intersect.zig -target aarch64-linux -mcpu=baseline+neon -O ReleaseFast -fno-emit-bin -femit-asm=build/zig-aarch64.s
```
