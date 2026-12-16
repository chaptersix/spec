# Would SIMD help Go ScheduleSpec exclusions?

Go 1.27.4 on Linux amd64 · Ryzen AI MAX+ 395

**Yes for long scans of large exclusion sets. Keep the current default.**
On the original 64-rule case, AVX2 increased lookup time by 5.7% and
AVX-512 by 6.5%. At 2,048 rules with no matching exclusion, AVX-512
reduced time from 98.4 to 64.1 ns, saving 34.3 ns per lookup. On the
same plan with rotating cursors it saved 45.6 ns. A source-level rule
count alone cannot predict the benefit. At 1,024 rules, moving 32 matches
from the end to the front changed AVX-512 from 33% less elapsed time
to 5% more for the fixed cursor.

If real specs frequently scan hundreds of exclusions per candidate, test
a guarded AVX2 path for 512 or more rules with a portable fallback. Check
the actual distribution of blocks visited, CPU support and cancellation
latency before selecting a cutoff. AVX-512 saved only another 5 ns over
AVX2 on the 2,048-rule miss. Nothing here changes default evaluation.

## Median numeric seek time

Nanoseconds per complete lookup. Fixed columns repeat one cursor. Rotating
columns vary the cursor on the same plan. The control uses the stock
algorithm with the SIMD compiler flag. [Raw samples](go-simd.csv) include
all 240 trials and the rotating controls.

| Case | Stock | Control | AVX2 | AVX-512 | Rotating stock | Rotating AVX2 | Rotating AVX-512 |
|---|---:|---:|---:|---:|---:|---:|---:|
| Original 64 | 1565.6 | 1562.6 | 1654.5 | 1666.7 | 95.7 | 103.4 | 103.9 |
| Miss 4 | 92.7 | 93.4 | 93.4 | 93.7 | 96.0 | 97.0 | 96.9 |
| Miss 64 | 55.1 | 55.8 | 57.1 | 58.5 | 56.9 | 62.5 | 62.8 |
| Miss 256 | 58.4 | 58.8 | 57.3 | 58.5 | 61.6 | 62.8 | 63.3 |
| Miss 512 | 63.9 | 64.4 | 59.0 | 58.6 | 67.9 | 64.9 | 63.8 |
| Miss 1,024 | 75.8 | 75.9 | 62.3 | 60.3 | 84.3 | 71.5 | 68.7 |
| Miss 2,048 | 98.4 | 98.0 | 69.1 | 64.1 | 128.4 | 89.7 | 82.8 |
| Tail 64 | 829.5 | 829.3 | 876.3 | 881.6 | 68.5 | 74.7 | 75.5 |
| Tail 256 | 970.6 | 978.3 | 908.3 | 947.7 | 74.7 | 75.1 | 76.0 |
| Tail 1,024 | 1522.8 | 1518.8 | 1084.7 | 1025.3 | 104.1 | 84.7 | 80.7 |
| Early 1,024 | 842.6 | 843.3 | 875.3 | 885.9 | 93.4 | 81.5 | 78.5 |
| Fold 257 | 165.3 | 165.4 | 156.9 | 159.3 | 104.8 | 103.3 | 101.9 |

The earlier Rust AVX2 experiment measured 62.0 ns for Miss 2,048 and 2,958.9 ns for Original 64.
That experiment used a different spec revision and a Rust driver. Treat
these as context, not a head-to-head language ranking.

## Compilation and retained memory

Median JSON compilation in µs / approximate live bytes per plan including
a source copy. The memory estimate uses heap deltas across 64 held
documents after GC. Every unjittered seek allocated zero bytes. Fold
allocated 32 bytes per seek in every build.

| Case | Stock | AVX2 | AVX-512 |
|---|---:|---:|---:|
| Original 64 | 75.3 / 22,845 | 73.5 / 27,581 | 75.0 / 34,621 |
| Miss 256 | 340.8 / 91,261 | 336.3 / 91,261 | 341.7 / 98,301 |
| Miss 1,024 | 1,498 / 381,757 | 1,474 / 381,757 | 1,477 / 381,757 |
| Miss 2,048 | 3,184 / 750,413 | 3,223 / 750,413 | 3,261 / 750,413 |

Padding raises retained memory for small specs. At 1,024 and 2,048 all
lanes are full, and all three layouts retain the same measured bytes.
Compilation time was close across builds and dwarfs the ns saved in one
seek. Amortize it by reusing the same compiled plan.

## What the comparison measures

The ordinary [Go index](../exclusions.go) uses one bit per exclusion. It
intersects six local clock and date fields for 64 rules in one block,
then checks the surviving rules' year predicates. Below eight rules it
scans directly. This experiment keeps the same cutoff and replaces each
indexed block with either four 64-bit lanes (AVX2) or eight (AVX-512).
It still checks years in rule order. A cancellation check runs once per
block, so the wider versions can examine more rules between polls.

[Go build overlays](../experiments/go-simd/build.py) keep the changes
out of default builds. Stock uses standard Go. Control enables
`GOEXPERIMENT=simd` on the unmodified source. Both vector variants use
`simd/archsimd` under the same flag, with GOAMD64=v1. I verified 256-bit
`vpand` and 512-bit `vpandq` in the respective matching loops. The
comparison includes the changed layout, loop count and polling frequency.
It cannot isolate instruction throughput alone.

## Cases and limits

Each operation calls the real Go JSON document's iterator for one numeric
result. The plan is compiled, without a seek cache. The original 64-rule
case excludes minutes 0–63 from midnight and returns 01:04 UTC for the
exclusive midnight cursor. Miss cases accept the first candidate. Tail
cases reject 32 successive candidates using the final 32 rules. Early
uses the same 1,024 rules with those 32 first. Fold uses explicit years,
New York's repeated hour and 90 seconds of jitter.

Five fresh processes per case and build, pinned to CPU 3 with GOMAXPROCS=1.
The runner rotates build order and records medians of per-process means.
Timed loops run for at least 50 ms. Fixed seeks use groups of 128. Rotating
seeks use 256 cursors spread over a week on the same plan. The latter can
change how often a rule matches. Neither test models a cold fleet of many
independent specs. Timing differences of a few ns deserve repeat testing.

## Reproduce

Use an amd64 host with AVX2 and AVX-512 support. The experimental binaries
check the relevant CPU feature at compilation of the schedule. These are
forced variants with no production dispatch or fallback.

```sh
python3 experiments/go-simd/build.py
python3 experiments/go-simd/run.py --check
taskset -c 3 python3 experiments/go-simd/run.py > build/go-simd.csv
python3 experiments/go-simd/summary.py < build/go-simd.csv
go test ./...
for mode in avx2 avx512; do
  GOEXPERIMENT=simd go test -overlay build/$mode.json -race .
done
```

The build script adjusts one structural test in each overlay. Its 137
rules occupy one wide block instead of three scalar blocks. All matching
assertions are unchanged. Default Go tests and race tests on each overlay
passed. The [comparison driver](../experiments/go-simd/run.py) originally checked 100
sequential occurrences plus 256 independent seeks per case across 34 cases against stock
Go, comparing nominal, actual and warning values. The weekly UTC regression brings the current count to 35. Extra cases cover word
boundaries, year predicates, a date before 2000, and day and year blackouts.
