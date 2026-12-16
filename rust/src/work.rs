//! Per-test counters for search work. No instrumentation in library builds.
use crate::{recurrence, timestamp, Plan};
use serde::Deserialize;
use std::cell::Cell;

thread_local! {
    pub static MONTHS: Cell<i64> = const { Cell::new(0) };
    pub static DAYS: Cell<i64> = const { Cell::new(0) };
    pub static TRANSITIONS: Cell<i64> = const { Cell::new(0) };
    pub static CYCLES: Cell<i64> = const { Cell::new(0) };
    pub static REJECTED: Cell<i64> = const { Cell::new(0) };
}

#[derive(Deserialize, Debug)]
struct Work {
    months: i64,
    days: i64,
    transitions: i64,
    cycles: i64,
    rejected: i64,
}

fn take() -> Work {
    Work {
        months: MONTHS.replace(0),
        days: DAYS.replace(0),
        transitions: TRANSITIONS.replace(0),
        cycles: CYCLES.replace(0),
        rejected: REJECTED.replace(0),
    }
}

#[derive(Deserialize)]
struct Case {
    name: String,
    source: String,
    after: String,
    want: String,
    #[serde(flatten)]
    limit: Work,
}

#[test]
fn search_work() {
    let cases: Vec<Case> = serde_json::from_str(include_str!("../tests/data/work.json")).unwrap();
    for case in cases {
        let after = timestamp(&case.after).unwrap();
        let want = timestamp(&case.want).unwrap();
        let next: Box<dyn Fn() -> _> = if case.source.starts_with('{') {
            let p = Plan::compile(&case.source).unwrap();
            Box::new(move || p.occurrences(after, "").next().unwrap().unwrap().next)
        } else {
            let p = recurrence::Plan::compile(&case.source).unwrap();
            Box::new(move || p.next_after(after).unwrap().unwrap())
        };
        let mut limit = case.limit;
        take();
        for run in 1..=2 {
            assert_eq!(next(), want);
            let got = take();
            println!("{} lookup {run}: {got:?}", case.name);
            assert!(
                got.months <= limit.months
                    && got.days <= limit.days
                    && got.transitions <= limit.transitions,
                "outside work budget {limit:?}"
            );
            assert_eq!(got.cycles, limit.cycles);
            assert_eq!(got.rejected, limit.rejected);
            limit.months = 1;
            limit.days = 1;
            limit.transitions = 4;
            limit.cycles = 0;
        }
    }
}

#[test]
fn cached_dense_blackouts() {
    use chrono::Duration;

    let cases: Vec<Case> = serde_json::from_str(include_str!("../tests/data/work.json")).unwrap();
    for name in ["dense", "excluded-years", "split-years"] {
        let case = cases.iter().find(|case| case.name == name).unwrap();
        let plan = Plan::compile(&case.source).unwrap();
        let mut cache = plan.seek_cache(1);
        let start = timestamp(&case.after).unwrap();
        let end = timestamp(&case.want).unwrap();
        take();
        let first = cache.seek(start, "first").unwrap().unwrap();
        assert_eq!(first.nominal, end);
        assert!(first.compute_limit_warning);
        assert_eq!(take().rejected, case.limit.rejected);
        for (before, warning) in [(86400, false), (86401, true), (1, false)] {
            let cursor = end - Duration::seconds(before) + Duration::milliseconds(999);
            let event = cache.seek(cursor, "second").unwrap().unwrap();
            assert_eq!(event.nominal, end);
            assert_eq!(event.compute_limit_warning, warning);
            assert_eq!(take().rejected, 0, "repeat search in {}", case.name);
        }
        assert_eq!(cache.seek(start, "first").unwrap(), Some(first));
        assert_eq!(take().rejected, 0);
        let following = cache.seek(end, "").unwrap();
        let expected = (name != "dense").then(|| end + Duration::seconds(1));
        assert_eq!(following.map(|x| x.nominal), expected);
    }
}
