# Temporal scheduler spec

Standalone Go and Rust evaluators for Temporal ScheduleSpec. The reference is
Temporal's worker scheduler, which calculates nominal and jittered occurrences
from intervals, calendars, exclusions, and time zones. This repository adds
client-side APIs and tools around that calculation.

[What this adds](#what-this-adds) · [Quick start](#quick-start) · [Compatibility](#compatibility) · [Verification](#verification) · [Performance](#performance)

## What this adds

- **Standalone evaluation.** Use independent Go and Rust libraries, JSON command-line tools, or a Go WebAssembly preview. Evaluate schedules without connecting to a Temporal cluster. [Client contract](CLIENTS.md)
- **Validation that preserves the input.** Verify and return the original JSON bytes, including cron comments and duplicate rules. Strict validation distinguishes invalid input from a valid schedule with no future occurrence. Callers can require a match after a chosen time. [Verification API](CLIENTS.md#verify-without-rewriting)
- **Bounded, resumable lookups.** Give a search a deadline or checkpoint budget. Pause and resume the same in-memory search across work slices, including exclusion scans and jitter lookahead. [Resource controls](CLIENTS.md#resource-controls)
- **Efficient forward and repeated reads.** Iterate forward for previews or backfills, skip covered spans, and optionally cache overlapping searches. The Go planner tracks a cursor and pending jitter across previews. [Evaluation strategies](#evaluation-strategies)
- **Experimental recurrence options.** Choose how calendars handle nonexistent and repeated local times, or use a separate bounded iCalendar RRULE evaluator. [Supported options](docs/recurrence-preview.md)

## Quick start

Use Go 1.27.4 and stable Rust with Cargo. Go consumers can run `go test ./...` without Rust. The Rust crate builds independently with `cargo test --locked --manifest-path rust/Cargo.toml`. From a clean checkout, run `make rust-package-check` with rustfmt and Clippy to check docs, lint all targets, package the crate locally and run its unpacked tests offline.

```sh
make native-check
build/schedule < checks/requests.jsonl
rust/target/release/temporal-schedule-spec < checks/requests.jsonl
printf '%s' '{"cronString":["@daily # keep this"]}' | build/verify
```

See [native client contract](CLIENTS.md) for byte-preserving verification, strict admission rules, optional future-match checks and ownership. No client SDK or Temporal cluster is required.

## Performance

Run `make measure` to compare Go and Rust compilation, lookup, iteration,
allocation and retention on synthetic workloads. The harness checks result
parity before timing. See the [benchmark data](measurements/README.md) for measurement scope.

### Evaluation strategies

* **Single reads.** The pinned worker searches again for the following occurrence and hashes the seed even with zero jitter. Both engines here skip that work below one millisecond and use direct arithmetic for a single eligible weekly UTC time. With jitter, the next raw occurrence still caps the draw, even when an exclusion removes that occurrence.
* **Forward reads.** For a page or backfill, an iterator keeps the next candidate from each source and advances every source tied at the winning time. Go also merges compatible calendars one field at a time. These optimizations leave the submitted rules intact.
* **Exclusions.** Go indexes eight or more exclusions in blocks of 64. Rust scans the rules. Both can skip entire covered days or years. The [Rust and Zig](measurements/simd.md) and [Go](measurements/go-simd.md) SIMD experiments remain opt-in because gains depend on rule count, match position and reuse.
* **Reuse.** Keep the compiled plan. Leave the optional seek cache off for ordinary reads. In a [separate Go study](CLIENTS.md#overlapping-reads), four slots cut overlapping New York lookups with jitter from 274 to 54 ns but raised a sequence of misses from 37 to 67 ns.

### What can safely be reused?

**Different seeds can reuse the same calendar search.** The optional [per-reader cache](CLIENTS.md#overlapping-reads) stores the nominal time and its raw jitter bound. Each lookup draws jitter with the caller’s seed. A later cursor can still change the warning even if the same nominal wins. Both engines recount dense UTC rejections arithmetically and repeat a sparse search when the warning is uncertain. Go invalidates entries when the configured limits change.

**Named timezone rules can be shared across schedules.** In a [standalone test of 100,000 New York schedules](measurements/standalone.md#process-memory-with-100000-schedules), warm process memory fell from 475 to 94 MiB in Go and 358 to 74 MiB in Rust. Temporal’s worker already caches named zones, so these savings apply to standalone clients. Both engines keep customer-supplied TZif data private to the plan.

## Safety report

### Running without a hard iteration cap

The [pinned Temporal worker](_upstream/spec.go) can stop a lookup after a configured number of iterations. That count is a poor estimate of CPU cost. One candidate can require a long search across calendars and timezone transitions. A single arithmetic jump can account for billions of candidates.

**Even two exclusion rules can force billions of checks.** In the [search work analysis](measurements/search-work.md), a calendar fires every second. Two rules exclude seconds 0–29 and 30–59 throughout 2000–2099. Starting just after midnight UTC on January 1, 2026, the pinned worker loop would walk over two billion rejected seconds with its hard limit disabled. [Both engines here inspect one rejection](measurements/search-work.md#work-per-scalar-lookup), return January 1, 2100 UTC and preserve the warning.

To prove that several exclusions cover a whole day, both engines group rules with identical date conditions and check all 60 seconds of every minute. A single hole defeats this whole-day proof. For dense UTC matches they count skipped seconds through the inclusive end, preserving the default warning at 86,400 rejections. Different date conditions or sparse sources can still require many checks.

**An alternative service policy** is to disable the hard candidate cap, retain warnings for observability and [schedule each lookup in slices](CLIENTS.md#resumable-native-lookups).

1. Give each operation a deadline and a checkpoint budget. Go exposes `Search.Step(ctx, budget)`. Rust exposes `search.resume(budget, canceled)`. Ordinary synchronous calls remain available.
2. If the slice ends early, keep the same search and leave the committed cursor unchanged. The search retains the best candidate so far, calendar progress, rejection count and any unfinished jitter lookahead. It runs no background work while suspended.
3. Let another request run. Resume with a fresh budget when capacity is available. Give live generation priority over previews and backfills. Bound input sizes, active and suspended searches, and queue depth globally and per namespace.

A checkpoint budget is cooperative. It guarantees neither a fixed CPU cost nor a hard deadline. The service must decide when to abandon stale work. Each search has one owner, lives in memory and must be discarded when its inputs or policy change. Close abandoned Go searches and drop abandoned Rust searches.

| Outcome | What the caller knows |
| --- | --- |
| Slice spent or canceled | The answer is unknown. Resume the same search. For ordinary Go context calls, retry from the last committed cursor. |
| Configured Go hard limit reached | This lookup ended with `ErrComputeLimitExceeded`. Resuming it cannot bypass the limit. |
| Completed with no occurrence | The search established exhaustion within the supported horizon. Preserve any warning. |

Go keeps the existing hard limit available for compatibility. A nonpositive maximum disables it. A resumable lookup samples the policy once on its first live slice. Even proof of total exclusion cannot justify silently returning empty success if the compatibility path owes the caller a warning or limit error. See the [decision and boundary tests](docs/search-progress.md#decision-on-fully-excluded-schedules).

### Protecting customer schedules

* **Keep the source and optimize privately.** The JSON verifiers return accepted bytes unchanged, including comments inside cron strings and duplicate rules. Duplicate matches still produce one occurrence. Go can derive a canonical view on demand. A server that only received a protobuf cannot recover the original JSON formatting.
* **Separate admission from finding a future run.** [Strict verification](CLIENTS.md#verify-without-rewriting) rejects impossible rules and malformed exclusions without requiring a future search on every write. A valid past year can pass admission. Use `--after` to require an actual later occurrence. Keep a compatible reader for persisted and manual-only schedules that strict admission rejects.
* **Handle transitions of any size.** Both calculators search periods of constant UTC offset. They skip missing times and emit both copies of repeated times by default. On Lord Howe Island, a 30-minute gap removes 02:15 but leaves 02:30 valid. The [executable examples](checks/schedule_examples.py) also cover fractional start bounds and interval phases. Pin matching zone data before comparing results.
* **Keep pending fires visible.** A nominal 00:01:00 occurrence with jitter might be due at 00:01:07.381. At 00:01:04 a fresh seek from the current clock would miss it. The [Go planner](planner_test.go) retains the previous cursor across unchanged updates, so preview still shows that fire. Tests also reconstruct the planner between batches from the saved cursor, spec and seed. The planner owns these cursors for preview and traversal.

## Further reading

The [Rust and Zig SIMD study](measurements/simd.md) and [Go SIMD study](measurements/go-simd.md) compare exclusion matching, compilation cost and memory across rule counts and match positions. Both experiments are opt-in. Run `make simd-check` on amd64 with AVX2, AVX-512, Go with `GOEXPERIMENT=simd` support, Rust and Zig 0.14.1. Set `ZIG` to the compiler path if needed.

For potential new formats, see [RRULE and industry scheduling standards](docs/recurrence-standards.md).

## Experimental DST and RRULE previews

See the [supported profile and runnable examples](docs/recurrence-preview.md) for opt-in native gap and fold selection and the independent iCalendar evaluators. Run `make recurrence-check` to compare them against UTC dateutil expansions and local transition vectors. No Temporal protobuf or server behavior is changed.

## Go

```go
package main

import (
    "fmt"
    "time"
    scheduler "github.com/chaptersix/spec"
    schedulepb "go.temporal.io/api/schedule/v1"
)

func main() {
    spec, err := scheduler.Compile(&schedulepb.ScheduleSpec{
        CronString: []string{"30 9 * * 1-5"},
        TimezoneName: "America/Chicago",
    })
    if err != nil { panic(err) }
    it := spec.Iterator("example", time.Date(2026, 3, 6, 0, 0, 0, 0, time.UTC))
    for range 5 {
        r, err := it.Next()
        if err != nil { panic(err) }
        if r.Next.IsZero() { break }
        fmt.Println(r.Nominal, r.Next)
    }
}
```

Treat the compiled spec and its canonical representation as immutable. Use GetNextTime for an arbitrary seek and one Iterator per forward traversal. Iterator.Next is terminal on exhaustion or error. Jitter lookahead considers the following raw candidate, including excluded matches.

A Planner has a single owner. Preview retains pending jitter and Advance consumes an inclusive actual-time boundary. Save Cursor alongside the spec and seed. Use a separate planner for backfills. Update retains the cursor and compiled state on a protobuf-equal input. Changed inputs take effect after the later of the current cursor and supplied effective time. This is an experimental client policy. It does not implement server persistence, overlap policies or conflict tokens.

## Compatibility

This project uses the [Temporal worker scheduler](https://github.com/temporalio/temporal) as its base and compatibility reference. [_upstream](_upstream) contains copies of the original scheduler files. The Go compatibility tests compare results against a frozen standalone extraction in [internal/legacy](internal/legacy). See the [MIT license and copyright notices](LICENSE).

Strict admission rejects incomplete or impossible rules and malformed exclusions. A fractional start time now excludes the preceding whole second. Two other intentional corrections can change output. Constant-offset search skips gaps and emits both copies of a repeated time. Floor division restores interval events before the first phase. Whole-second truncation is unchanged. The sparse-year shortcut assumes named IANA offsets within a day of UTC, and is disabled for custom TZif and Local. Use the same timezoneData bytes across clients for reproducibility.

Benchmark rule counts refer to input calendars. Go can merge these into fewer execution sources without changing the canonical API representation.

## Verification

| Command | Coverage |
| --- | --- |
| `go test ./...` | Adapted upstream tests, frozen reference, synthetic schedule fixtures, UTC-second checks, merge, preview and iterator regressions |
| `go test -run '^$' -fuzz '^FuzzLegacy$' -fuzztime=30s .` | Chained outputs, warnings, errors and canonical forms outside the intentional differences |
| `make oracle` | Python 3.9+ UTC enumeration around 2026 offset changes, interval arithmetic and Lord Howe's partial gap |
| `make java-oracle` | Adds Java 21 ZoneRules.getValidOffsets against the same cases |
| `make mutations` | Inject five isolated faults through Go overlays and check for specific test failures |
| `make union-bench` | Weekly UTC union experiments for 1 to 10,000 rules |
| `make fleet` | Linux process memory and cache reuse for 100,000 simple schedules |
| `make measure` | [Native timing, allocations and retained plan memory](measurements/README.md) |
| `make models` | Quint 0.35.0 finite tests and seeded simulations |
| `make verify` | Quint and Apalache 0.62.4 bounded checks through nine steps for Calendar and Generator and seven for Planner, and the finite Search and Fold query domains, requiring Java and an initial checker download |
| `make native-check` | Native Go and Rust CLI parity, seeded exclusion checks, search work counters, Go race checks, vet and Rust tests |
| `make measure-work` | [Seed replay, search bounds and measurements](measurements/search-work.md) for compilation, first and repeated lookups and retained memory |
| `make schedule-examples` | Fixed expected results for Go and Rust scheduling semantics |
| `make parity-transitions` | Both native implementations against the independent UTC enumeration corpus |

Install Quint with `npm install -g @informalsystems/quint@0.35.0`.

### What the models cover

- Fold.qnt checks all 7,488 single-query combinations of label, offset jump, policy, cursor and interval phase on twelve UTC ticks.
- Resume.qnt simulates a paused lookup over two six-tick streams. It checks the earliest survivor, exact rejection count, limit and raw successor used for jitter against direct set operations.
- Search.qnt checks a complete single seek against direct UTC tick enumeration for all 319,488 combinations of day, hour and exclusion masks, interval mode, cursor and offset jump. Every input is an initial state, hence Apalache depth zero. The finite calendar has three four-hour days. Repeated calls run separately in seeded simulations. Five mutations challenge minimality, gap, fold and exclusion handling.
- Calendar.qnt exercises a finite offset change, interval arithmetic and a two-source merge. These checks do not cover the full calendar parser or IANA transition rules.
- Generator.qnt partitions a three-start ledger across pause and manual actions. Its patch is a no-op, migration changes a version flag, and sets conceal duplicates. Nine steps cannot reach the last jittered fire.
- Planner.qnt checks a single serialized owner against an independent ledger with two finite revisions, one exclusion, maximum legal jitter, clock jumps, one-result batches, unchanged updates, replacements and checkpoint recovery. It compares counts, order, remaining starts and preview after every action. The targeted test reaches exhaustion. Abort and restore are atomic abstractions of a discarded write and a reload. Retry uses the same state transition as wake.

Run `make models` for deterministic tests, seeded simulation and seven deliberate Planner faults that must produce invariant violations. Run `make verify` for bounded symbolic checks. TestPlannerLedger runs 200 seeded traces of 20 operations against Go with the same nominal fixtures and explicit jitter caps. It reuses the production hash. TestQuintPlannerTraces additionally drives both Go ownership modes from 11 selected Quint ITF traces, checking accepted counts, checkpoints, revisions, last fire, preview and returned times. The fixture uses a seed matching the modeled whole seconds and pins the real milliseconds. Regenerate with `python3 checks/trace_planner.py`. The normal Go tests read the committed fixture without Quint. Run `make models` to detect drift. Finite checks cannot establish implementation equivalence. Rust preview is checked separately by differential tests. Neither distributed ownership, crash consistency, real migration, nor unbounded liveness is established.

Run `rust/target/release/temporal-schedule-spec tzdb` to identify the Rust database. Pass the same three environment variables shown below to `make parity-transitions`. The Python generator reads zone1970.tab on Linux. To match the JDK database, compile the corresponding IANA release with zic, then run the following with absolute paths.

```sh
ZONEINFO=/path/to/compiled PYTHONTZPATH=/path/to/compiled ZONE_TAB=/path/to/source/zone1970.tab make java-oracle
```

The 2026c corpus had 20,974 cases. The 2026f corpus had 20,674. A mismatched Java database produced 264 disagreements in the first corpus. All three agreed on the matched 2026f corpus.

For optional Google Calendar comparisons, save complete events.instances pages for a compatible, timed recurrence and run `python3 checks/gcal.py preview.json page1.json page2.json`. Supply one unjittered preview array over the same finite window. Compare fold policies explicitly. This helper reads local exports only.
