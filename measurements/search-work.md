# Adversarial checks and search work

Run `make native-check` and `make recurrence-check` from the repository root.
Use the [matching timezone setup](../docs/recurrence-preview.md#verification-and-limits).
The 12 December 2026 run used tzdb 2026f, Go 1.27.4 and Rust 1.98.1.
The default seed is 554512 with 48 trials per generator. Each trial derives
its own random stream from the seed and zero-based index.

```sh
python3 -B checks/adversarial.py --seed 33 --trials 500
python3 -B checks/recurrence.py --seed 33 --trials 3000
python3 -B checks/clock.py --seed 33 --trials 3000
python3 -B checks/clock.py --seed 33 --trial 42
python3 -B checks/recurrence.py --replay failure.json
```

For a recurrence mismatch, save the printed JSON pair of request and
expected result as failure.json or pipe it to `--replay -`. Both drivers
check the exact compiled source. Each RRULE page and its sequence of scalar
lookups must match the ordered UTC oracle, including exhaustion. The clock
oracle steps civil seconds by the given interval. The monthly oracle lists
weekend labels, round-trips them through UTC to discard gaps and takes a
signed position. Both apply explicit sets after COUNT. Malformed mutations
and the 16,384 and 16,385 byte cases exercise admission.

The native check compares verifier output byte for byte, enumerates raw
UTC seconds through a bounded end time and compares single-result requests
with pages. It checks jitter against the next raw tick and compares exact
jitter between engines. The oracle does not independently implement FarmHash.
Seed 33 passed 60,010 generated recurrence requests and 1,002 native specs
with 2,341 single lookups per engine.

## Work per scalar lookup

Run the counters separately from timing. Go uses a serial tagged test with
process-wide atomic counters. Rust uses thread-local counters in unit tests.
[Shared cases](../rust/tests/data/work.json) specify first-lookup regression budgets.
The tests also check the returned instant and repeat the same query on the
same plan. The numbers below give first and repeated work in that order.

```sh
go test -tags workcounts -run '^TestSearchWork$' -v .
cargo test --locked --manifest-path rust/Cargo.toml --lib search_work -- --nocapture
make -s measure-work
```

| Case | Go | Rust |
| --- | --- | --- |
| Ordinary UTC monthly | 1 / 1 month and day | 1 / 1 month and day |
| New York monthly, 900th slot | 901 / 1 months, 232 / 2 transition probes | 901 / 1 months, 75 / 0 transition probes |
| Every 61 seconds filtered to seconds 0 and 17, millionth slot | 347 / 0 cycles skipped, 15 / 1 day visits | 347 / 0 cycles skipped, 16 / 1 day visits |
| One-second UTC interval excluding January 1 | 1 / 1 rejection inspected | 1 / 1 rejection inspected |
| Split 2000–2099 blackout, seconds 0–29 and 30–59 | 1 / 1 rejection inspected | 1 / 1 rejection inspected |
| Overlapping hour and minute rules covering January 1 | 1 / 1 rejection inspected | 1 / 1 rejection inspected |
| Correlated minute and second rules leaving second 30 open | 29 / 29 rejections inspected | 29 / 29 rejections inspected |
| Every UTC second from 2026, excluding 2000–2099 | 1 / 1 rejection inspected | 1 / 1 rejection inspected |

Month counts cover clock selection buckets. Go uses day buckets directly
for subdaily rules. Rust groups them by month and also counts the synthetic
day used to size a cycle. Day visits count entries to date selection loops.
Transition probes count finite Go zone boundaries (including POSIX tail
boundaries) and Rust transitions examined by the gap visitor. Rust can
generate only positive jumps in the recurring tail. Counts depend on tzdb
encoding. They exclude timezone work inside ordinary wall resolution.

## Bounds and remaining cost

* The civil horizon 2000 through 2100 contains 1,212 months and 36,890 days.
  A forward monthly clock traversal can visit all 1,212 months. A first
  COUNT lookup can traverse once to rank the cutoff and again to select
  the answer. Repeated queries reuse the cutoff. Page filling, positional
  selection, gap corrections and exclusions can revisit buckets.
* For a subdaily interval I with U frequency units per day, the phase repeats
  after I / gcd(I, U) days, at most 9,999 days. After skipping full cycles
  the residual rank in a gap-free cycle is smaller than its population.
  A search starting partway through a day can touch an extra day bucket.
  Missing labels restore rank and can extend the residual traversal across
  cycles. Each day can require scanning 24 hours and 60 minutes per hour
  with second masks. The calendar horizon still limits forward progress.
* A one-second interval or wildcard calendar supplies every raw UTC
  second. In UTC, a matching all-day exclusion therefore permits an
  exact count through the end of that day. A full-year exclusion permits
  the same calculation through contiguous covered years. Both paths clip
  at the schedule end. The counters above measure actual candidates
  inspected. The warning and any configured Go cap use logical candidates,
  including the skipped ticks.
* For other streams, after the warning threshold, full-year exclusions
  permit jumps to safe offset boundaries. Go checks each constant-offset
  period and keeps enumerating if a hard cap requires an exact count.
  Rust uses the extreme offsets to bound the jump and inspects uncertain
  instants at year edges. Explicit year masks only prove total coverage
  of inclusions with contained explicit years. Wildcards can fire in 1999.
* Partial-day exclusions with identical date predicates now combine into
  whole-day proofs when their clock masks cover every second. Different
  predicates or incomplete days can still force one lookup per
  rejected tick. There are 4,133,980,800 UTC seconds from the epoch through
  2100. Each lookup can inspect multiple sources and exclusions. The
  regression budgets cover the fixtures only. See the
  [caller controls](../CLIENTS.md#resource-controls) for cancellation.

## Time and memory

The original five-case [recorded CSV](search-work.csv) reports median timing over three runs.
Compilation is timed separately. The first lookup averages 128 fresh plans
with an answer check. Warm timings reuse one plan. Go reports runtime
allocation deltas and approximate post-GC heap growth per held plan.
A separate Rust counting allocator measures requested bytes and live heap
including the vector of plans. Both share the input text. Retained bytes
are reported on the first row for each plan after lookup and exclude shared
source storage. The two allocators have different accounting and rounding.

The monthly lookup fell from 92.9 to 0.75 microseconds in Go and from 74.1
to 0.39 microseconds in Rust. The first lookup over 74 excluded UTC years
took 407 ns in Go and 224 ns in Rust. The January 1 fixture took 101 ns
and 96 ns respectively. All five cases recorded zero allocations per
lookup. Shared-host timings vary.
