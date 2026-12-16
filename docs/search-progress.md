# Scheduler search decisions and resumable evaluation

A schedule that fires every second and excludes 2000 through 2099 can
require over two billion lookups before midnight on January 1, 2100 UTC. A perfectly ordinary blackout
can cause the same kind of work on a smaller scale.

The audit proposed a year mask and a hard iteration limit. Two observations
shaped the implementation.

* Explicit years cover 2000–2100. A wildcard can also fire in 1999, and an
  exclusion ending in 2099 leaves 2100 available. Treating an explicit
  range as universal would lose valid results.
* A raw candidate can cost an interval division or a search through many
  calendar fields and zone transitions. Conversely, one arithmetic jump
  can account for billions of rejected candidates. A candidate count alone
  tells us little about the CPU consumed.

For the measured limits and reproduction commands see [search work](../measurements/search-work.md).
The [client contract](../CLIENTS.md#resource-controls) describes caller deadlines.
The service still owns input size, queue capacity, concurrency and fairness
across namespaces. Keep the existing Go limit available for compatibility.

## Decision on fully excluded schedules

Go’s `findCandidate` applies the caller’s search policy even when a schedule is fully excluded.
Strict compilation can already reject a proven exclusion with `ErrNoMatch`.
The compatibility path through `SpecBuilder.NewCompiledSpec` accepts the
schedule and applies the caller’s iteration policy during evaluation.

A proof that no occurrence survives says nothing about which threshold
the search reaches before the schedule ends. A hard limit can produce
`ErrComputeLimitExceeded`. Exhaustion can carry `ComputeLimitWarning`.
Returning an empty result immediately would erase both outcomes.

Skip covered spans when the evaluator can preserve those outcomes. The
same requirement applies when several exclusion rules jointly cover a span.
See [the mirrored-calendar tests](../spec_test.go) and
[the end-time and limit boundary tests](../exclusions_test.go).

## Multi-rule skip proofs

The evaluator groups partial clock rules by identical date predicates,
including the year set and wildcard status. For each hour and minute, the
union of selected seconds must cover all 60 positions. A hole invalidates
the proof. The original rule order and strict admission stay unchanged.
The proof only permits existing safe day and year jumps. Dense UTC jumps
count raw ticks through the inclusive end. Other streams retain their
existing warning and hard-limit restrictions. Different date predicates
can still require enumeration.

## Resumable evaluation

Use the [native lookup APIs](../CLIENTS.md#resumable-native-lookups)
when cancellation should retain partial work. The caller owns one search
bound to the compiled plan, seed and exclusive cursor. Its internal progress
never changes a planner or a durable cursor.

* Go uses `iter.Pull` to suspend the ordinary evaluator at
  its cancellation checkpoints. The suspended stack keeps nested calendar
  and transition loops, the current source minimum, rejection count and
  jitter lookahead. Close an abandoned search. Ordinary reads create no
  coroutine.
* Rust retains an explicit phase, source index, bounded
  calendar window, candidate minimum, rejection count and exclusion
  position. The raw lookahead phase keeps the accepted nominal and ignores
  exclusions while locating its jitter cap. Dropping a search releases it.

For fixed inputs and policy, any sequence of suspensions followed by
completion must agree with uninterrupted evaluation. [Go tests](../search_test.go)
and [Rust tests](../rust/tests/search.rs) force one-step slices and compare
results across tied sources, gap and fold policies, exclusions, jitter
and exhaustion. Go also counts probes across cancellation and compares
split exclusions to a slow walk around warning and hard-limit boundaries.
[Resume.qnt](../models/Resume.qnt) checks the finite two-source model under
seeded pauses. Simulation does not prove general equivalence or liveness.

RRULE would also require COUNT rank and explicit-date merge state.
