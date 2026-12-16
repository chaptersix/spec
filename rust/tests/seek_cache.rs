use temporal_schedule_spec::{timestamp, CompileError, Plan};

#[test]
fn ranges_respect_seeds_boundaries_and_exhaustion() {
    let plan = Plan::compile(r#"{"cronString":["0,3,5,8 0 0 1 1 * 2026"],"excludeCalendar":[{"second":"3"}],"jitter":"4s"}"#).unwrap();
    let base = timestamp("2026-01-01T00:00:00Z").unwrap();
    for size in [0, 1, 4] {
        let mut cache = plan.seek_cache(size);
        for ms in [-1, 0, 1, 2999, 4999, 5000, 8000, 9000, 0, -1] {
            let after = base + chrono::Duration::milliseconds(ms);
            for seed in ["653", "two", "", "another owner with a longer seed"] {
                let expected = match plan.occurrences(after, seed).next() {
                    None | Some(Err(CompileError::NoMatch)) => None,
                    Some(result) => Some(result.unwrap()),
                };
                assert_eq!(cache.seek(after, seed).unwrap(), expected);
            }
        }
    }
}

#[test]
fn skipped_count_can_drop_below_warning_threshold() {
    let plan = Plan::compile(r#"{"interval":[{"interval":"1s"}],"excludeCalendar":[{"dayOfMonth":"1","second":"*","minute":"*","hour":"*"}]}"#).unwrap();
    let mut cache = plan.seek_cache(4);
    let start = timestamp("2026-01-01T00:00:00Z").unwrap();
    for (offset, warning) in [(-1, true), (0, false), (-1, true)] {
        let after = start + chrono::Duration::seconds(offset);
        let event = cache.seek(after, "").unwrap().unwrap();
        assert_eq!(event.compute_limit_warning, warning);
    }
}

#[test]
fn portable_interval_exclusions_follow_the_compiled_zone() {
    use temporal_schedule_spec::CompileOptions;
    let source =
        r#"{"cronString":["TZ=America/New_York @every 5s"],"excludeCalendar":[{"second":"5"}]}"#;
    let after = timestamp("2026-01-01T05:00:00Z").unwrap();
    for (portable_zones, seconds) in [(false, 5), (true, 10)] {
        let plan = Plan::compile_with_options(
            source,
            CompileOptions {
                portable_zones,
                ..Default::default()
            },
        )
        .unwrap();
        let mut cache = plan.seek_cache(1);
        for cursor in [after, after + chrono::Duration::seconds(1)] {
            let event = cache.seek(cursor, "").unwrap().unwrap();
            assert_eq!(event.next, after + chrono::Duration::seconds(seconds));
        }
    }
}

#[test]
fn sparse_blackout_counts_occurrences_instead_of_elapsed_seconds() {
    let plan = Plan::compile(r#"{"interval":[{"interval":"2s"}],"excludeCalendar":[{"dayOfMonth":"1-2","second":"*","minute":"*","hour":"*"}]}"#).unwrap();
    let mut cache = plan.seek_cache(1);
    let start = timestamp("2026-01-01T00:00:00Z").unwrap();
    for (offset, warning) in [(-1, true), (0, false)] {
        let event = cache
            .seek(start + chrono::Duration::seconds(offset), "")
            .unwrap()
            .unwrap();
        assert_eq!(event.nominal, start + chrono::Duration::days(2));
        assert_eq!(event.compute_limit_warning, warning);
    }
}
