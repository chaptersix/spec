use temporal_schedule_spec::{timestamp, FoldPolicy, GapPolicy::*, Plan};

#[test]
fn order_and_coalesce_at_resolved_instants() {
    let source = r#"{"timezoneName":"America/New_York","cronString":["15,45 2 * * *","15 3 * * *","45 1 * * *"]}"#;
    for (mode, expected) in [
        (ShiftForward, vec!["06:45", "07:15", "07:45"]),
        (ShiftBackward, vec!["06:15", "06:45", "07:15"]),
        (NextValid, vec!["06:45", "07:00", "07:15"]),
        (Skip, vec!["06:45", "07:15"]),
    ] {
        let plan = Plan::compile_with_dst(source, FoldPolicy::Both, mode).unwrap();
        let mut cursor = timestamp("2026-03-08T06:00:00Z").unwrap();
        let page = plan.preview(cursor, "", expected.len() + 1).unwrap();
        for (i, hm) in expected.iter().enumerate() {
            let want = format!("2026-03-08T{hm}:00Z");
            assert_eq!(page[i].nominal, want);
            assert_eq!(plan.verify_after(cursor).unwrap().nominal, want);
            cursor = timestamp(&want).unwrap();
        }
        assert!(page.last().unwrap().nominal.starts_with("2026-03-09"));
    }
}

#[test]
fn shifted_inclusion_can_escape_an_exclusion() {
    let source = r#"{"timezoneName":"America/New_York","calendar":[{"hour":"2","minute":"30"}],"excludeCalendar":[{"hour":"2","minute":"30"}]}"#;
    assert!(Plan::compile(source).is_err());
    let plan = Plan::compile_with_dst(source, FoldPolicy::Both, ShiftForward).unwrap();
    let first = plan
        .verify_after(timestamp("2026-01-01T00:00:00Z").unwrap())
        .unwrap();
    assert_eq!(first.nominal, "2026-03-08T07:30:00Z");
}

#[test]
fn explicit_and_recurring_transitions() {
    for (name, cron, after, want) in [
        (
            "Pacific/Apia",
            "0 12 30 12 *",
            "2011-12-29T23:00:00Z",
            "2011-12-30T22:00:00Z",
        ),
        (
            "Australia/Lord_Howe",
            "15 2 * * *",
            "2026-10-03T15:00:00Z",
            "2026-10-03T15:45:00Z",
        ),
        (
            "Europe/Dublin",
            "30 1 * * *",
            "2050-03-27T00:00:00Z",
            "2050-03-27T01:30:00Z",
        ),
        (
            "America/New_York",
            "30 2 * * *",
            "2050-03-13T06:00:00Z",
            "2050-03-13T07:30:00Z",
        ),
    ] {
        let source = format!(r#"{{"timezoneName":"{name}","cronString":["{cron}"]}}"#);
        let plan = Plan::compile_with_dst(&source, FoldPolicy::Later, ShiftForward).unwrap();
        assert_eq!(
            plan.verify_after(timestamp(after).unwrap())
                .unwrap()
                .nominal,
            want
        );
    }
}
