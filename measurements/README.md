# Native schedule costs

Run `make measure` with the same zone data for both runtimes. To capture CSV, run
`make measure-build` then `python3 checks/measure.py > results.csv`.
The archived comparison used the same benchmark harness and Go evaluator
with two versions of the Rust evaluator.

## Median cost of 100 formatted results

The two CSV files contain the original and optimized runs. Times below are
microseconds. Allocation totals cover one whole batch. Retained bytes cover one
compiled plan and its own copy of the submitted text.

| Input | Go µs | Rust before µs | Rust after µs | Go allocated B | Rust allocated B before → after | Go retained B | Rust retained B |
|---|---:|---:|---:|---:|---:|---:|---:|
| 60s interval | 22.9 | 17.6 | 14.8 | 8,896 | 26,112 → 13,200 | 631 | 425 |
| Every second, New York | 84.0 | 35.0 | 33.1 | 8,896 | 28,312 → 13,200 | 4,047 | 3,626 |
| Berlin fall fold | 50.9 | 6,356 | 54.8 | 8,896 | 34,912 → 13,200 | 1,959 | 1,749 |
| 2100 rule before dense rule | 79.2 | 36,361 | 35.8 | 8,912 | 34,912 → 13,216 | 4,239 | 3,645 |
| 32 weekly rules | 170.2 | 1,470 | 173.1 | 9,184 | 461,716 → 13,485 | 8,247 | 6,284 |
| 128 weekly rules | 239.0 | 5,162 | 294.3 | 9,952 | 1,728,904 → 14,253 | 21,428 | 15,249 |
| 64 exclusions | 31.3 | 107.6 | 27.8 | 8,896 | 31,084 → 13,200 | 22,341 | 7,274 |

The daily32 and daily128 CSV labels denote unions of weekday-specific rules with
90 seconds of jitter. Exact heads let Rust reuse candidates across a batch.
It still scans the head array. For 128 rules, that batch went from 77,804
allocations to 203, including 200 output strings. The retained size was unchanged.
Compiling those rules from JSON cost Go 449 µs and 275,008 allocated bytes,
and Rust 107 µs and 56,867 bytes. Reuse a compiled plan across requests when possible.
Go's unformatted iterator needed 1,056 bytes for that batch and zero for the
interval and dense cases. A numeric Rust iterator would let consumers avoid
formatting and provide a comparable measurement of evaluation alone.

## Measurement limits

Linux amd64, Xeon Platinum 8573C, Go 1.27.4 with GOMAXPROCS=1, Rust 1.100.1
release, tzdb 2026f. Each case checks 100 identical results before timing.
The harness alternates engines and takes column medians over five fresh processes.
Each timed loop warms up once and runs for at least 60 ms and three operations.
Compilation includes parsing. Queries start with a compiled plan and format
nominal and actual timestamps without transport or JSON response encoding.
These are synthetic wall times in a shared environment. Small differences can
be noise. No production CPU profile or tail latency is inferred.

Go uses runtime allocation counters and post-GC heap deltas. A separate Rust
binary counts requested allocation sizes, charging reallocations at the new
size. It samples three operations per process. Both retention estimates average
512 live plans including their storage slots after warmup. Shared runtime data,
allocator overhead, fragmentation and stack space are not consistently counted
across runtimes. These figures cannot predict peak RSS or worker capacity.
