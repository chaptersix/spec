# Standalone schedule evaluation

Use the ordinary Go evaluator for the common path. The weekly indexes stay in
a test file. Go needs no Rust runtime, foreign interface, model checker or
client-side planner to compute a next time.

## Recommended defaults

Keep the compiled spec across calls. Use direct evaluation for one occurrence and a forward iterator for catch-up, backfill and matching-time pages. Leave the optional seek cache disabled until server traces demonstrate enough overlapping reads to offset misses and retained memory.

For future action previews, measure how often successive lists overlap. Before reusing a suffix, check pending jitter, changes to the schedule or zone data, action limits, catch-up and retries against full recomputation. The portable planner does not retain preview pages.

## Process memory with 100,000 schedules

[Before](fleet-before.csv) and [after](fleet.csv) are Linux snapshots from
separate processes per zone and engine. Each schedule picks a distinct second of
the week and has one rule. A cold pass builds 100,000 plans and reads one result
each. A warm pass reuses all of them. Then every other plan is evicted, retaining
inputs, and a final pass rebuilds the missing half. Pass checksums must agree.

| Zone | Engine | Warm RSS before → after MiB | Additional live bytes per plan after | Cold / warm / refill ms after |
|---|---|---:|---:|---:|
| UTC | Go | 92.6 → 92.6 | 232 | 381 / 32 / 157 |
| UTC | Rust | 78.5 → 68.8 | 544 | 249 / 100 / 153 |
| New York | Go | 475.2 → 93.8 | 232 | 302 / 71 / 226 |
| New York | Rust | 357.8 → 74.0 | 592 | 303 / 109 / 226 |

Additional live bytes subtract the inputs snapshot including empty cache slots.
Go holds decoded protobufs and measures heap after forced collection. Rust holds
JSON strings and counts requested live allocations including boxed plans. Its
allocation counters add overhead. Use the uninstrumented numeric benchmark for
cross-engine timing. Fleet pass times are single observations. Cache hit rates
are controlled scenarios, not production estimates.

The standalone Go builder now shares named zones. Temporal's worker already
has a cache, so the baseline overstates the potential server savings. One-shot
Compile still loads named zones independently. Rust borrows static tzdb rules.
Both keep supplied TZif data separate. The New York Go cold pass triggered two
automatic GCs with 95 µs of total pauses. The warm pass triggered none.
Evicting half the plans cut live memory by 11.6 MB in Go and 29.6 MB in Rust,
yet RSS fell only about 3.6 MiB and 0 MiB respectively. Go's unused bytes in
in-use spans grew from 8.2 to 19.8 MB. RSS includes allocator retention, runtime
and mapped pages. These snapshots cannot isolate fragmentation or peak RSS.

## Union experiment

[Results](unions.csv) cover build, one result and 100 results. To summarize a fresh run, pipe `make union-bench` into `python3 checks/bench_summary.py`. Each algorithm
starts from the same precomputed weekly UTC minute slots. The test compares
against the real evaluator across duplicates and week boundaries. No DST, date
predicates, jitter or exclusions are timed. The heap starts cold for each query.

| Rules | Linear ns for one | Heap ns | Hierarchical mask ns | Sorted ns |
|---:|---:|---:|---:|---:|
| 1 | 6.8 | 8.8 | 13.1 | 10.4 |
| 4 | 10.2 | 19.4 | 12.4 | 14.5 |
| 128 | 111 | 877 | 14.3 | 18.3 |
| 1,000 | 783 | 8,762 | 11.0 | 56.7 |
| 10,000 | 9,406 | 90,071 | 9.9 | 142 |

A one-rule mask costs 1,408 bytes to build versus 8 for a slot. The linear
scan wins for one and four rules. Dense weekly masks are worth investigating
for large *eligible* specs only. The sorted slice wins the 10,000-rule batch
but takes 761 µs to build. These results do not justify a production threshold.
