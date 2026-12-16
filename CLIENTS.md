# Native client contract

The Go package and the [native Rust crate](rust/README.md) implement the same ScheduleSpec contract independently. Rust consumers can use a Cargo path dependency. Registry publication and downstream SDK adoption remain open. The Go interval bridge experiments under ports are isolated from these builds. There are no downstream SDK bindings in this repository.

## Verify without rewriting

Run `make native` with Go, Cargo and rustc. Each command reads **one bare ScheduleSpec** on standard input. Success writes the original bytes to standard output, including line breaks and duplicate rules. Failure writes a JSON diagnostic to standard error and exits nonzero. Save the result separately from the input.

```sh
build/verify < customer.json > verified.json
rust/target/release/temporal-schedule-spec verify < customer.json > rust-verified.json
cmp customer.json verified.json
cmp customer.json rust-verified.json
```

Add `--after 2026-01-01T00:00:00Z` to either verifier to require an occurrence strictly after the cursor. Without that flag the verifier checks admission independently of the current clock. A past year is valid. A calendar restricted to February 29, 2100 is impossible. A valid spec with every rule demonstrably covered by an exclusion is reported as no_match.

| Outcome | Meaning |
| --- | --- |
| invalid_spec | The input cannot be compiled under the strict contract. Inspect the error for rule details. |
| no_match | The verifier proved complete exclusion or a query exhausted the supported horizon. |
| invalid_request | Invalid command input, such as a malformed cursor or count. |
| search_limit | A configured Go search bound was reached. Do not interpret this as exhaustion. |

Calendar strings use Temporal defaults. Structured calendars require nonempty ranges for every field except year. Empty and exclusion-only specs fail strict admission, including specs intended solely for manual triggers. This policy is stricter than the server. Unknown JSON fields are rejected. Go unwraps field diagnostics with errors.As into *SpecError and supports errors.Is with ErrInvalidSpec and ErrNoMatch.

## Go ownership

- Compile borrows a read-only ScheduleSpec. Original returns the same pointer. Never modify the input while the plan is alive.
- CompileJSON keeps the original immutable string and the derived plan. Source returns that text. No JSON reserialization is used for round trips.
- NewBorrowedPlanner borrows each input throughout its use, including updates. NewPlanner owns one snapshot to isolate caller mutations. Validation happens before replacing an existing plan.
- VerifySpec performs admission checks. VerifyAfter requires a witness. GetNextTime and Iterator.Next keep the conventional zero result at normal exhaustion. CanonicalView explicitly constructs the old normalized representation only when requested. CleanSpec is a legacy in-place mutator and should never receive borrowed customer data.

## Rust ownership

The crate borrows the original UTF-8 document for the lifetime of the plan. Parsing and backend masks still allocate. Callers can pattern-match CompileError::Invalid and CompileError::NoMatch.

```rust
use temporal_schedule_spec::{Plan, timestamp};

fn main() {
    let raw = r#"{"cronString":["30 9 * * MON-FRI"],"timezoneName":"America/Chicago"}"#;
    let plan = Plan::compile(raw).unwrap();
    assert_eq!(plan.source(), raw);
    let cursor = timestamp("2026-03-06T00:00:00Z").unwrap();
    let instant = plan.occurrences(cursor, "namespace-id").next().unwrap().unwrap();
    assert!(instant.next > cursor);
    let first = plan.verify_after(cursor).unwrap();
    let batch = plan.preview(cursor, "namespace-id", 10).unwrap();
    assert_eq!(first.nominal, batch[0].nominal);
}
```

Use `plan.occurrences(after, seed)` for numeric UTC timestamps. The first empty lookup yields `Err(CompileError::NoMatch)` once. Exhaustion after a result returns `None`. Every error ends the iterator. The first lookup avoids a per-calendar candidate array. Named zones use shared static tzdb rules and custom timezone data remains private to the plan.

## Overlapping reads

Go and Rust leave seek caching off by default. The Go planner keeps the compiled spec across calls and uses a forward iterator for batches. Single-result advances and previews skip the per-source candidate array unless a preview must search from before the current time to catch pending jitter. The planner discards iterator state after each call.

Use a small cache when queries revisit the same window on one immutable plan. Give each concurrent reader its own cache. The cache holds up to the requested number of recent searches, scans those entries linearly and reuses scratch space sized for the largest jitter seed seen. Zero slots disable reuse. Choose the capacity in application code.

In Go, both a compiled spec and a JSON document expose the same constructor.

```go
cache := plan.NewSeekCache(4)
result, err := cache.SeekContext(ctx, after, seed)
```

Use `cache.Seek(after, seed)` for synchronous reads or `cache.Iterator(seed, after)` to walk a batch. Serialize calls to iterators sharing a cache. A canceled lookup leaves its cursor retryable and adds no entry. Go samples the current iteration and warning limits on every request and invalidates entries when either changes. Enable reuse across planner calls with `planner.SetSeekCacheSize(4)`. A changed spec starts an empty cache of the same size.

Rust exposes the cache in default builds. The former `fleet` feature and `fleet::Cache` alias remain compatible.

```rust
let mut cache = plan.seek_cache(4);
let result = cache.seek(after, seed)?;
```

Rust returns `Ok(None)` on exhaustion. Go returns the usual zero times with any applicable warning. Both engines keep the nominal occurrence and its raw successor jitter bound, then draw jitter using the current seed. Cursors can move backward. A later cursor before the same nominal can reuse a previous search when the warning is still known. Dense UTC exclusions allow counting rejected seconds exactly. Warned sparse searches require a fresh count when the cursor advances. Errors never become cache entries.

For a single forward walk, start with an ordinary iterator. In a local Go benchmark, four slots reduced overlapping New York reads with jitter from 274 to 54 ns per lookup. A one-second interval with no hits rose from 37 to 67 ns. Direct weekly UTC reads took 37 ns after specialization, down from 136 ns, and cached reads took 34 ns. These are medians of three runs on Linux amd64 with a Ryzen AI Max+ 395. The benchmark rotates 60 cursors and two seeds on an already compiled plan.

```sh
go test -run '^$' -bench '^BenchmarkSeekCache' -benchmem -benchtime=200ms -cpu=1 -count=3 .
```

## Batch protocol and limits

For previews, pipe one envelope per line into `build/schedule` or `rust/target/release/temporal-schedule-spec`. See [requests](checks/requests.jsonl). Compare parsed timestamps, warning flags and error codes. The first empty page returns no_match. Shorter nonempty pages are valid. Diagnostics and JSON object key ordering may differ.

The two parsers share a tested JSON subset. Go uses protobuf JSON. Rust uses typed Serde fields with camelCase and snake_case aliases. Both engines treat null fields as absent and reject null list elements. Arbitrary protobuf JSON spellings, exotic durations, system-local zones and all custom TZif variants can still differ. Pin the zone database or provide identical timezoneData. For exact protobuf wire fidelity keep the original wire bytes in the caller.

## Portable timezone admission

Select `--portable` on the native preview, verifier and native DST preview
drivers. On the Rust verifier use `verify --portable [--after RFC3339]`.
Go callers use `CompileOptions{PortableZones: true}.Compile(spec)` or
`.CompileJSON(raw)`. Rust callers pass `CompileOptions` with
`portable_zones: true` to `Plan::compile_with_options`. Include this choice,
fold and gap policies and zone data identity in cache keys.

The portable option validates the schedule zone from `TZ=` and `CRON_TZ=`
on every cron expression, including `@every`. All prefixes must agree.
Intervals stay epoch-based. A local exclusion uses the resolved schedule
zone. The default retains the historical behavior of discarding interval
zone prefixes. Portable named-zone admission rejects empty prefixes,
`Local`, `posixrules`, alternate `right/` and `posix/` trees and malformed
paths. Zone availability still depends on the runtime database. RRULE
always uses its own named-zone checks.

## Resource controls

For a Go lookup on an already compiled plan, pass the caller's context to
`GetNextTimeContext`. Share one deadline across the entire page or backfill
slice when calling `Iterator.NextContext`. A caller can derive that deadline
from the request's remaining time and its own operation budget.

```go
ctx, cancel := context.WithTimeout(parent, budget)
defer cancel()
result, err := plan.GetNextTimeContext(ctx, seed, cursor)
```

The search runs synchronously and checks cancellation inside candidate,
source, calendar and transition loops. A canceled lookup returns
`context.Canceled` or `context.DeadlineExceeded`. Retry from the same cursor.
The iterator invalidates partially refreshed heads. A timeout leaves the
answer unknown. Never persist exhaustion or advance a generation boundary
on that basis. For shadow comparisons, record the sample as incomplete.

A deadline bounds elapsed search time cooperatively. It cannot cap aggregate
CPU across requests or the memory needed to parse an input. At the service
boundary, bound request bytes and rule counts before compilation. Limit
active work globally and per namespace, with a bounded queue. Give live
generation priority over previews, backfills and optional shadow samples.
For repeated expensive requests, apply backoff and resume from committed
progress. Monitor queue delay, lookup duration and cancellations by operation.

The default warning at 86,400 rejected raw instants remains observable.
Existing Go builder limits retain their sentinel error. The context API
applies to native Go evaluation. Rust, RRULE and compilation still need
external isolation for hard deadlines. Service admission, scheduling of
workers, persisted version selection and rollout live with the integrating
server. The prototype supplies the evaluator and [measured regression
cases](measurements/search-work.md).

### Resumable native lookups

For an expensive lookup, keep one search per caller and run it in slices.
A suspended search holds partial work in memory and performs no background
evaluation. Keep the committed cursor unchanged until the caller accepts
a completed result. Drop stale work on a plan, seed or policy change.

Go exposes the same constructor on a compiled spec and a JSON document.
The owner should defer cleanup for the lifetime of the entire lookup.

```go
search := plan.Search(seed, after)
defer search.Close()
result, done, err := search.Step(ctx, 256)
```

When `done` is false, the slice reached its checkpoint budget (nil error)
or the context ended (`ctx.Err()`). Pass a fresh context to the same
search for the next slice. Use `search.Resume(ctx)` for a context-only
slice. When `done` is true, handle errors first, including
`ErrComputeLimitExceeded`, then check zero times for exhaustion. Both
outcomes may carry a warning. Go samples dynamic limits once on the first
live slice. Close abandoned searches to release the suspended iterator.

Rust exposes `Plan::search`. For example, a caller with a deadline can use

```rust
let mut search = plan.search(after, seed);
let progress = search.resume(256, || std::time::Instant::now() >= deadline);
```

`Poll::Pending` means the budget ran out or the callback requested a pause.
Call `resume` again with a fresh budget and deadline. No executor or
waker is involved. `Poll::Ready` contains the evaluation result, with
`Ok(None)` for exhaustion. Drop the search to discard progress.

A zero budget does no new work. Completion is repeatable in both languages.
Budgets are engine-specific cooperative checkpoints. They do not measure
CPU time. Go can pause inside calendar loops. Rust checks between sources,
calendar windows of up to one UTC day, exclusion rules and skip proofs.
Processing a window or hashing a large seed may take time before returning
control. Bound the number of retained searches. Neither API persists
partial work across restarts or changes ordinary iterator cancellation.
