use std::task::Poll;
use temporal_schedule_spec::{timestamp, CompileError, FoldPolicy, GapPolicy, Plan};

fn compare(plan: &Plan<'_>, start: &str) {
    let after = timestamp(start).unwrap();
    let expected = match plan.occurrences(after, "653").next() {
        Some(Err(CompileError::NoMatch)) | None => None,
        Some(r) => Some(r.unwrap()),
    };
    let mut search = plan.search(after, "653");
    assert!(search.resume(0, || panic!()).is_pending());
    let mut calls = 0;
    if let Poll::Ready(result) = search.resume(100, || {
        calls += 1;
        calls == 2
    }) {
        assert_eq!(calls, 1);
        assert_eq!(result.unwrap(), expected);
        return;
    }
    assert_eq!(calls, 2);
    for _ in 0..100_000 {
        assert!(search.resume(100, || true).is_pending());
        if let Poll::Ready(item) = search.resume(1, || false) {
            assert_eq!(item.unwrap(), expected);
            assert_eq!(
                search.resume(0, || panic!()).map(Result::unwrap),
                Poll::Ready(expected)
            );
            return;
        }
    }
    panic!("search failed to make progress");
}

#[test]
fn single_steps_match_fresh_lookups() {
    for (source, start) in [
        (
            r#"{"cronString":["0,3,5,8 0 0 1 1 * 2026","@every 5s"],"excludeCalendar":[{"second":"3"}],"jitter":"4s"}"#,
            "2025-12-31T23:59:59.999Z",
        ),
        (
            r#"{"cronString":["0 0 * * MON"],"jitter":"72s"}"#,
            "2100-12-31T00:00:00Z",
        ),
        (
            r#"{"cronString":["@every 1s"],"endTime":"2026-01-01T00:00:02Z","excludeCalendar":[{"second":"1-2"}]}"#,
            "2026-01-01T00:00:00Z",
        ),
        (
            r#"{"cronString":["0 0 0 1 1 * 2100"],"jitter":"123s"}"#,
            "2026-01-01T00:00:00Z",
        ),
        (
            r#"{"cronString":["@daily"],"startTime":"2026-01-01T00:00:00.01Z"}"#,
            "2025-12-31T00:00:00Z",
        ),
    ] {
        compare(&Plan::compile(source).unwrap(), start);
    }
}

#[test]
fn overlapping_clock_rules_and_holes() {
    let cases: Vec<serde_json::Value> =
        serde_json::from_str(include_str!("data/work.json")).unwrap();
    for case in cases {
        let source = case["source"].as_str().unwrap();
        if source.starts_with('{') {
            compare(
                &Plan::compile(source).unwrap(),
                case["after"].as_str().unwrap(),
            );
        }
    }
}

#[test]
fn transition_slices() {
    for fold in [
        FoldPolicy::Both,
        FoldPolicy::Earlier,
        FoldPolicy::Later,
        FoldPolicy::Skip,
    ] {
        for gap in [
            GapPolicy::Skip,
            GapPolicy::ShiftForward,
            GapPolicy::ShiftBackward,
            GapPolicy::NextValid,
        ] {
            let p=Plan::compile_with_dst(r#"{"timezoneName":"America/New_York","cronString":["30 2 * * SUN","30 1 * * SUN"],"jitter":"7200s"}"#,fold,gap).unwrap();
            for start in [
                "2026-03-07T06:59:59Z",
                "2026-03-08T06:45:00Z",
                "2026-11-01T04:00:00Z",
                "2026-11-01T05:30:00Z",
            ] {
                compare(&p, start);
            }
        }
    }
}
