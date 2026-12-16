use temporal_schedule_spec::{timestamp, CompileError, Plan};

#[test]
fn source_and_exhaustion() {
    let input = "  { \"cron_string\":[\"0 0 * * * 2025\",\"0 0 * * * 2025\"] }\n";
    let plan = Plan::compile(input).unwrap();
    assert_eq!(plan.source().as_ptr(), input.as_ptr());
    assert_eq!(plan.source(), input);
    assert!(matches!(
        plan.verify_after(timestamp("2026-01-01T00:00:00Z").unwrap()),
        Err(CompileError::NoMatch)
    ));
}

#[test]
fn invalid_is_not_exhausted() {
    for input in [
        r#"{}"#,
        r#"{"calendar":[{"dayOfMonth":"31","month":"Apr"}]}"#,
        r#"{"structuredCalendar":[{}]}"#,
        r#"{"cronString":["@daily"],"excludeCalendar":[{"hour":"25"}]}"#,
        r#"{"interval":[{"interval":"2s","phase":"2s"}]}"#,
    ] {
        assert!(
            matches!(Plan::compile(input), Err(CompileError::Invalid(_))),
            "{input}"
        );
    }
}
#[test]
fn fold_and_partial_gap() {
    for (s, after, first, second) in [
        (
            r#"{"cronString":["30 2 * * *"],"timezoneName":"Europe/Berlin"}"#,
            "2026-10-25T00:00:00Z",
            "2026-10-25T00:30:00Z",
            "2026-10-25T01:30:00Z",
        ),
        (
            r#"{"cronString":["15,30 2 * * *"],"timezoneName":"Australia/Lord_Howe"}"#,
            "2026-10-03T15:00:00Z",
            "2026-10-03T15:30:00Z",
            "2026-10-04T15:15:00Z",
        ),
    ] {
        let result = Plan::compile(s)
            .unwrap()
            .preview(timestamp(after).unwrap(), "", 2)
            .unwrap();
        assert_eq!(result[0].next, first);
        assert_eq!(result[1].next, second);
    }
}

#[test]
fn numeric_exhaustion_and_no_match_are_distinct() {
    let plan = Plan::compile(
        r#"{"interval":[{"interval":"1s"}],
        "startTime":"2026-01-01T00:00:00.001Z","endTime":"2026-01-01T00:00:01Z"}"#,
    )
    .unwrap();
    let start = timestamp("2025-12-31T23:59:59Z").unwrap();
    let mut iter = plan.occurrences(start, "");
    let first = iter.next().unwrap().unwrap();
    assert_eq!(first.nominal, timestamp("2026-01-01T00:00:01Z").unwrap());
    assert_eq!(first.next, first.nominal);
    assert!(!first.compute_limit_warning);
    assert!(iter.next().is_none());
    assert!(iter.next().is_none());
    let mut empty = plan.occurrences(first.next, "");
    assert!(matches!(empty.next(), Some(Err(CompileError::NoMatch))));
    assert!(empty.next().is_none());
    assert!(matches!(
        plan.preview(first.next, "", 1),
        Err(CompileError::NoMatch)
    ));
    assert_eq!(plan.preview(start, "", 100).unwrap().len(), 1);
}

#[test]
fn numeric_fold_matches_formatted_page_and_independent_lookups() {
    let plan = Plan::compile(
        r#"{"cronString":["*/5 * * * *", "*/10 2 * * *"],
        "timezoneName":"Europe/Berlin", "jitter":"800s",
        "excludeCalendar":[{"hour":"2","minute":"15"}]}"#,
    )
    .unwrap();
    let start = timestamp("2026-10-25T00:00:00Z").unwrap();
    let mut iter = plan.occurrences(start, "seed");
    let mut cursor = start;
    let page = plan.preview(start, "seed", 40).unwrap();
    assert_eq!(page.len(), 40);
    for row in page {
        let item = iter.next().unwrap().unwrap();
        let single = plan.occurrences(cursor, "seed").next().unwrap().unwrap();
        assert_eq!(item, single);
        assert_eq!(item.nominal, timestamp(&row.nominal).unwrap());
        assert_eq!(item.next, timestamp(&row.next).unwrap());
        assert_eq!(item.compute_limit_warning, row.compute_limit_warning);
        assert!(item.nominal > cursor);
        assert!(
            item.next >= item.nominal && item.next < item.nominal + chrono::Duration::minutes(5)
        );
        cursor = item.next;
    }
}
