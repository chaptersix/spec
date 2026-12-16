# Mixed planner fleet

This Linux experiment measures a single serialized owner per schedule. Rust
performs calendar and interval searches, timezone conversion, exclusions and
FarmHash for every path. Rust and Zig implement the page and update policy
separately. The Zig path crosses the C ABI for each seek. These results do
not compare independent timezone libraries or measure production dispatch.

## What changed

The native Rust `SeekCache` separates the next accepted nominal
time and jitter cap from the seed-specific draw. Four entries per immutable
plan cache recent searches. For a seek at second A returning nominal B,
any seek in [A, B) has the same next nominal and raw jitter cap. A later
cursor cannot increase the skipped count, but it can clear a warning. For
dense UTC schedules, every intervening second is a rejection. Recalculate
the warning using the exclusive cursor and cached nominal. Other warned
searches require an exact cursor match. Empty suffixes stay empty.

The [search work fixtures](../../../rust/tests/data/work.json) cover a one-day and
a 74-year blackout. Each first lookup inspects one rejection. The cached
range tests require zero additional inspections on either side of the
86,400-rejection warning threshold. Run them with
`cargo test --locked --manifest-path rust/Cargo.toml`.
The timings below predate this optimization.

On a miss the full evaluator handles the input. No timezone approximation
or special calendar grammar is required. Each draw uses the current owner's
seed. Owners share a cache only for the same plan and access it serially.

The control shares compiled plans too, with caching disabled and a fresh
Rust iterator for each seek. It uses the same page algorithm as cached Rust.
The comparison includes scratch buffer reuse and repeated seeks within a
transaction. It does not predict gains over a persistent streaming iterator.

## Latency

Each pass processes 4,096 owners with distinct eight-character seeds.
Each owner previews two results, applies a no-op update, advances through
the first actual time inclusively, discards that write, restores the
checkpoint and retries. Pass 2 also changes the revision with an effective
time one second after the accepted fire. The table gives median milliseconds
per pass across 15 warm passes from three processes, rotating engine order.
Setup and first pass are separate in the [CSV](../../../measurements/mixed-fleet.csv).
Hardware was an AMD Ryzen AI MAX+ 395 with affinity to logical CPU 3.

| Case | Plans | Uncached Rust | Cached Rust | Zig with Rust cache | Rust speedup |
| --- | ---: | ---: | ---: | ---: | ---: |
| utc | 32 | 3.277 | 0.882 | 0.976 | 3.71× |
| gap | 32 | 9.643 | 0.885 | 0.969 | 10.90× |
| fold | 32 | 10.032 | 0.890 | 0.988 | 11.27× |
| jitter | 32 | 2.166 | 1.269 | 1.351 | 1.71× |
| exclude | 32 | 3.345 | 0.882 | 0.959 | 3.79× |
| union | 32 | 25.766 | 0.913 | 0.993 | 28.21× |
| mixed | 32 | 284.650 | 1.676 | 1.746 | 169.81× |
| mixed | 4096 | 284.484 | 49.637 | 49.697 | 5.73× |

UTC uses weekdays. Gap and fold start immediately before the relevant
01:00 hour on the 2026 New York transition dates, with rules at 01 and 02.
Jitter uses 60-second intervals with up to 17 seconds of jitter. Exclude
uses a per-second source and 64 exclusions, including seconds 0–9 at the
start of the hour. Union uses 32 cron rules with different field combinations.
Mixed combines the union, New York fall transition, 64 exclusions and 90
seconds of jitter. The excluded 01:31 still limits the 01:30 jitter.
Owners start synchronized. Sharing and repeated page reads explain why
the 32-plan case improves so much more than the distinct-plan case.

## Capacity

One cold lifecycle pass with a revision change for every owner. These runs
include the resident JSON and compiled plan per distinct revision. The
timings exclude setup, shown separately in the raw CSVs.

| Owners | Plans | Peak KiB, higher of both | Rust seconds | Zig with Rust cache seconds |
| ---: | ---: | ---: | ---: | ---: |
| [44,500,000](../../../measurements/mixed-capacity.csv) | 32 | 1,046,336 | 13.800 | 14.606 |
| [84,000](../../../measurements/mixed-unique.csv) | 84,000 | 1,017,116 | 1.351 | 1.351 |

A 24-byte owner contains a nanosecond cursor, revision index and eight
seed bytes. Even with zero other costs, 1 GiB holds at most 44,739,242
such records. Actual capacity depends on plan size and sharing. The runner
checks Linux VmHWM and sampled smaps_rollup RSS against 1,048,576 KiB.
These are successful measured counts, with no enforced cgroup limit.
The weekly experiment retained source per owner and performed less work
per pass, so its capacity and latency are not directly comparable.

## Scope and verification

The test driver replays all 11 committed Quint traces through uncached Rust,
cached Rust and the Zig policy. It checks exact millisecond jitter, pending
previews, no-op patches, changed revisions, exhaustion, inclusive advances,
retries, restores and aborted writes. It also compares 1,400 varied seeks to
the native evaluator and eight-event pages across DST and exclusions.
The benchmark checks pass checksums across engines. The Rust tests cover
warning boundaries, different seeds, cache eviction and empty suffixes.

Revisions here are prevalidated immutable indices. Callers would need to
map equivalent inputs to the same index. A restore uses a saved owner and
the same revision catalog. The experiment does not time protobuf equality,
compilation during updates, durable storage, concurrent access, dispatch
or crash recovery. It exercises the local planner policy for fixture dates
and seeds, not the full Temporal server.

## Reproduce

From the repository root on Linux x86-64 with Rust 1.98.1, Zig 0.14.1 and
Python 3, set ZIG to the binary path if necessary. Adjust CPU affinity and
counts for the host. The two capacity runs each require about 1 GiB free.

```sh
bash experiments/fleet/build-mixed.sh
build/mixed check
cargo test --locked --manifest-path rust/Cargo.toml
go test . -run 'Test.*Planner'
taskset -c 3 python3 experiments/fleet/mixed/run.py > build/mixed.csv
python3 experiments/fleet/mixed/summary.py < build/mixed.csv
taskset -c 3 python3 experiments/fleet/mixed/run.py capacity > build/shared.csv
taskset -c 3 python3 experiments/fleet/mixed/run.py unique > build/distinct.csv
```
