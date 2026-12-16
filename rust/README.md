# temporal-schedule-spec

Evaluate Temporal ScheduleSpec JSON in native Rust. The default crate validates a bare spec, borrows the original UTF-8 text and computes nominal and jittered UTC occurrences. It requires no Go or Zig runtime.

Use a path dependency on the repository's `rust` directory. This crate is pre-1.0 and unpublished.

```toml
[dependencies]
temporal-schedule-spec = { path = "../spec/rust" }
```

```rust
use temporal_schedule_spec::{timestamp, Plan};

let json = r#"{"cronString":["30 9 * * MON-FRI"],"timezoneName":"America/Chicago"}"#;
let plan = Plan::compile(json).unwrap();
let after = timestamp("2026-03-06T16:00:00Z").unwrap();
let first = plan.occurrences(after, "owner").next().unwrap().unwrap();
assert_eq!(first.nominal, timestamp("2026-03-09T14:30:00Z").unwrap());

let mut cache = plan.seek_cache(4);
assert_eq!(cache.seek(after, "owner").unwrap(), Some(first));
assert_eq!(plan.source(), json);
```

Keep the document alive while using its plan. Use one iterator per forward traversal or one mutable cache per reader for overlapping exclusive seeks. Cache capacity is a caller-selected count of entries. Zero disables reuse. Each seek applies the current seed and returns `Ok(None)` at exhaustion. An empty iterator reports `CompileError::NoMatch` on the first read. Handle invalid input and evaluation errors separately.

Run `cargo test --locked` from this directory. See the [client contract](https://github.com/chaptersix/spec/blob/main/CLIENTS.md) for admission, timezone and ownership details. Alternate gap and fold policies and the separate RRULE evaluator remain experimental.
