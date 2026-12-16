use temporal_schedule_spec::{recurrence::Plan, timestamp};

fn check(fragment: &str, expected: &[&str]) {
    let plan = Plan::compile(fragment).unwrap();
    assert_eq!(plan.source().as_ptr(), fragment.as_ptr());
    assert_eq!(plan.source(), fragment);
    let after = timestamp("1999-01-01T00:00:00Z").unwrap();
    let times: Vec<_> = expected.iter().map(|s| timestamp(s).unwrap()).collect();
    assert_eq!(plan.preview(after, 100).unwrap(), times);
    let mut cursor = after;
    for time in times {
        assert_eq!(plan.next_after(cursor).unwrap(), Some(time));
        assert_eq!(plan.preview(cursor, 1).unwrap(), vec![time]);
        cursor = time;
    }
    assert_eq!(plan.next_after(cursor).unwrap(), None);
    assert!(plan.preview(cursor, 1).unwrap().is_empty());
    assert!(plan.preview(cursor, 0).is_err());
    assert!(plan.preview(cursor, 101).is_err());
}

#[test]
fn spring_gap_does_not_consume_count_or_monthly_position() {
    check(
        "DTSTART;TZID=America/New_York:20260307T023000\nRRULE:FREQ=DAILY;COUNT=2",
        &["2026-03-07T07:30:00Z", "2026-03-09T06:30:00Z"],
    );
    check("DTSTART;TZID=America/New_York:20260208T023000\nRRULE:FREQ=MONTHLY;BYDAY=SU;BYSETPOS=2;COUNT=2",
        &["2026-02-08T07:30:00Z","2026-03-15T06:30:00Z"]);
}

#[test]
fn fall_fold_uses_first_copy_and_until_is_inclusive() {
    check(
        "DTSTART;TZID=America/New_York:20261101T013000\nRRULE:FREQ=DAILY;UNTIL=20261102T063000Z",
        &["2026-11-01T05:30:00Z", "2026-11-02T06:30:00Z"],
    );
}

#[test]
fn month_end_and_leap_day_keep_the_anchor() {
    check(
        "DTSTART:20260131T000000Z\nRRULE:FREQ=MONTHLY;COUNT=3",
        &[
            "2026-01-31T00:00:00Z",
            "2026-03-31T00:00:00Z",
            "2026-05-31T00:00:00Z",
        ],
    );
    check(
        "DTSTART:20920229T000000Z\nRRULE:FREQ=YEARLY;COUNT=3",
        &["2092-02-29T00:00:00Z", "2096-02-29T00:00:00Z"],
    );
}

#[test]
fn set_operations_follow_count_and_position() {
    check("EXDATE:20260529T090000Z,20260630T090000Z\r\nRRULE:FREQ=MONTHLY;BYDAY=MO,TU,WE,TH,FR;BYSETPOS=-1;COUNT=3\r\nDTSTART:20260430T090000Z\r\nRDATE:20260401T000000Z,20260529T090000Z\r\nRDATE:20260430T090000Z,20260801T000000Z\r\n",
        &["2026-04-01T00:00:00Z","2026-04-30T09:00:00Z","2026-08-01T00:00:00Z"]);
}

#[test]
fn weekly_interval_starts_on_monday() {
    check(
        "DTSTART:20260104T090000Z\nRRULE:COUNT=3;INTERVAL=2;FREQ=WEEKLY;BYDAY=SU,MO",
        &[
            "2026-01-04T09:00:00Z",
            "2026-01-12T09:00:00Z",
            "2026-01-18T09:00:00Z",
        ],
    );
}

#[test]
fn rejects_invalid_fragments() {
    for fragment in [
        "DTSTART:20260101T000000\nRRULE:FREQ=DAILY",
        "DTSTART:20260101T000000Z\nRRULE:FREQ=DAILY;COUNT=2;UNTIL=20260601T000000Z",
        "DTSTART:20260101T000000Z\nRRULE:FREQ=DAILY;COUNT=0",
        "DTSTART:20260101T000000Z\nRRULE:FREQ=DAILY;COUNT=1;COUNT=1",
        "DTSTART:20260101T000000Z\nRRULE:FREQ=WEEKLY;BYDAY=MO",
        "DTSTART:20260101T000000Z\nRRULE:FREQ=MONTHLY;BYDAY=TH;BYSETPOS=-1",
        "DTSTART:20260101T000000Z\nRRULE:FREQ=MONTHLY;BYDAY=TH;BYSETPOS=0",
        "DTSTART:20260101T000000Z\nRRULE:FREQ=DAILY;BYHOUR=12",
        "DTSTART:20260101T000000Z\nRRULE:FREQ=DAILY\n\n",
        "DTSTART:20260101T000000Z\nRRULE:FREQ=DAILY\nRDATE;TZID=UTC:20260101T000000",
        "DTSTART;TZID=America/New_York:20260308T023000\nRRULE:FREQ=DAILY",
        "DTSTART;TZID=America/New_York:20260301T023000\nRRULE:FREQ=DAILY\nEXDATE;TZID=America/New_York:20260308T023000",
    ] {assert!(Plan::compile(fragment).is_err(),"{fragment}")}
}

#[test]
fn week_start_changes_biweekly_grouping() {
    check(
        "DTSTART:20260104T090000Z\nRRULE:COUNT=3;INTERVAL=2;FREQ=WEEKLY;BYDAY=SU,MO;WKST=SU",
        &[
            "2026-01-04T09:00:00Z",
            "2026-01-05T09:00:00Z",
            "2026-01-18T09:00:00Z",
        ],
    );
}

#[test]
fn signed_month_days_coalesce_before_count_and_position() {
    check(
        "DTSTART:20240131T090000Z\nRRULE:FREQ=MONTHLY;BYMONTHDAY=31,-1;COUNT=3",
        &[
            "2024-01-31T09:00:00Z",
            "2024-02-29T09:00:00Z",
            "2024-03-31T09:00:00Z",
        ],
    );
    check(
        "DTSTART:20260101T090000Z\nRRULE:FREQ=MONTHLY;BYMONTHDAY=+01,-1,31;BYSETPOS=-2;COUNT=2",
        &["2026-01-01T09:00:00Z", "2026-02-01T09:00:00Z"],
    );
    check(
        "DTSTART:20260130T090000Z\nRRULE:FREQ=MONTHLY;BYMONTH=01,02;BYMONTHDAY=-1,-2,-3;BYDAY=MO,TU,WE,TH,FR;BYSETPOS=-1;COUNT=3",
        &["2026-01-30T09:00:00Z", "2026-02-27T09:00:00Z", "2027-01-29T09:00:00Z"],
    );
}

#[test]
fn yearly_selectors_expand_active_years() {
    check(
        "DTSTART:20260131T000000Z\nRRULE:FREQ=YEARLY;BYMONTH=1,2,3;INTERVAL=2;COUNT=3",
        &[
            "2026-01-31T00:00:00Z",
            "2026-03-31T00:00:00Z",
            "2028-01-31T00:00:00Z",
        ],
    );
    check(
        "DTSTART:20261130T000000Z\nRRULE:FREQ=YEARLY;BYMONTHDAY=-1;INTERVAL=2;COUNT=3",
        &[
            "2026-11-30T00:00:00Z",
            "2026-12-31T00:00:00Z",
            "2028-01-31T00:00:00Z",
        ],
    );
    check(
        "DTSTART:20960229T000000Z\nRRULE:FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=-1;INTERVAL=4;COUNT=2",
        &["2096-02-29T00:00:00Z", "2100-02-28T00:00:00Z"],
    );
}

#[test]
fn invalid_or_unsynchronized_selectors_fail_at_compile() {
    for rule in [
        "WEEKLY;WKST=XX",
        "MONTHLY;WKST=MO",
        "DAILY;BYMONTH=2",
        "WEEKLY;BYMONTHDAY=1",
        "YEARLY;BYMONTH=2",
        "MONTHLY;BYMONTH=1,01",
        "MONTHLY;BYMONTH=1,13",
        "MONTHLY;BYMONTH=+1",
        "MONTHLY;BYMONTH=001",
        "MONTHLY;BYMONTHDAY=1,",
        "MONTHLY;BYMONTHDAY=1,-0",
        "MONTHLY;BYMONTHDAY=1,-32",
        "MONTHLY;BYMONTHDAY=001",
        "MONTHLY;BYMONTHDAY=+1,01",
        "MONTHLY;BYMONTHDAY=-1",
        "MONTHLY;BYMONTHDAY=1,2;BYSETPOS=-1",
        "MONTHLY;BYMONTHDAY=1;BYDAY=FR",
        "MONTHLY;BYMONTH=1;BYSETPOS=1",
    ] {
        let fragment = format!("DTSTART:20260101T000000Z\nRRULE:FREQ={rule}");
        assert!(Plan::compile(&fragment).is_err(), "{fragment}");
    }
}

#[test]
fn ordinal_byday_uses_civil_calendar_before_gap_filtering() {
    check(
        "DTSTART;TZID=America/New_York:20260208T023000\nRRULE:FREQ=MONTHLY;BYDAY=2SU;COUNT=2",
        &["2026-02-08T07:30:00Z", "2026-04-12T06:30:00Z"],
    );
    check(
        "DTSTART:20260101T000000Z\nRRULE:FREQ=MONTHLY;BYDAY=+01TH,TH,-1MO;COUNT=5",
        &[
            "2026-01-01T00:00:00Z",
            "2026-01-08T00:00:00Z",
            "2026-01-15T00:00:00Z",
            "2026-01-22T00:00:00Z",
            "2026-01-26T00:00:00Z",
        ],
    );
    check(
        "DTSTART:20260101T000000Z\nRRULE:FREQ=YEARLY;BYDAY=1TH,-1TH;COUNT=3",
        &[
            "2026-01-01T00:00:00Z",
            "2026-12-31T00:00:00Z",
            "2027-01-07T00:00:00Z",
        ],
    );
    check(
        "DTSTART:20260101T000000Z\nRRULE:FREQ=YEARLY;BYMONTH=1,2;BYDAY=1TH;COUNT=2",
        &["2026-01-01T00:00:00Z", "2026-02-05T00:00:00Z"],
    );
    for rule in [
        "WEEKLY;BYDAY=1TH",
        "MONTHLY;BYDAY=0TH",
        "MONTHLY;BYDAY=-0TH",
        "MONTHLY;BYDAY=1TH,+01TH",
        "YEARLY;BYDAY=54TH,TH",
        "YEARLY;BYDAY=-001TH,TH",
        "YEARLY;BYDAY=-1TH",
    ] {
        assert!(Plan::compile(&format!("DTSTART:20260101T000000Z\nRRULE:FREQ={rule}")).is_err());
    }
}

#[test]
fn subdaily_phase_count_and_fold_seek() {
    check(
        "DTSTART;TZID=America/New_York:20260308T015900\nRRULE:FREQ=MINUTELY;INTERVAL=17;COUNT=2",
        &["2026-03-08T06:59:00Z", "2026-03-08T07:07:00Z"],
    );
    check(
        "DTSTART;TZID=Pacific/Apia:20111229T235959\nRRULE:FREQ=SECONDLY;COUNT=2",
        &["2011-12-30T09:59:59Z", "2011-12-30T10:00:00Z"],
    );
    check(
        "DTSTART;TZID=America/New_York:20261101T013000\nRRULE:FREQ=HOURLY;UNTIL=20261101T073000Z",
        &["2026-11-01T05:30:00Z", "2026-11-01T07:30:00Z"],
    );
    let p =
        Plan::compile("DTSTART;TZID=America/New_York:20261101T015959\nRRULE:FREQ=SECONDLY;COUNT=2")
            .unwrap();
    assert_eq!(
        p.preview(timestamp("2026-11-01T06:15:00Z").unwrap(), 1)
            .unwrap(),
        vec![timestamp("2026-11-01T07:00:00Z").unwrap()]
    );
    for rule in [
        "HOURLY;BYDAY=TH",
        "MINUTELY;BYMONTH=1",
        "SECONDLY;BYSECOND=1",
    ] {
        assert!(Plan::compile(&format!("DTSTART:20260101T000000Z\nRRULE:FREQ={rule}")).is_err());
    }
}

#[test]
fn count_bound_matches_uncounted_prefix_across_transitions() {
    for (start, rule) in [
        ("20260315T023000", "MONTHLY;BYDAY=SU;BYSETPOS=2"),
        ("20260101T023000", "MONTHLY;BYDAY=TH,1TH,-1MO"),
        ("20260101T023000", "YEARLY;BYDAY=1TH,-1TH"),
        ("20260101T023000", "YEARLY;BYDAY=TH;BYMONTHDAY=1,-1"),
        (
            "20260101T023000",
            "WEEKLY;BYDAY=TH,MO,SU;INTERVAL=3;WKST=SU",
        ),
        ("20260101T023000", "WEEKLY;INTERVAL=2"),
        ("20260101T023000", "DAILY;INTERVAL=2"),
        ("20260308T015959", "SECONDLY;INTERVAL=7"),
    ] {
        let base = format!("DTSTART;TZID=America/New_York:{start}\nRRULE:FREQ={rule}");
        let before = timestamp("2025-01-01T00:00:00Z").unwrap();
        let seq = Plan::compile(&base).unwrap().preview(before, 100).unwrap();
        for n in [1, 7, 75, 95] {
            let text = format!("{base};COUNT={n}");
            let plan = Plan::compile(&text).unwrap();
            assert!(plan.preview(seq[n - 1], 1).unwrap().is_empty(), "{text}");
            assert_eq!(plan.preview(before, 100).unwrap(), seq[..n], "{text}");
            assert_eq!(plan.preview(before, 1).unwrap(), seq[..1], "{text}");
        }
    }
}

#[test]
fn clock_expansion_and_filtering() {
    check("DTSTART:20260101T091530Z\nRRULE:FREQ=HOURLY;INTERVAL=2;BYHOUR=9,10,11;BYMINUTE=00,15;COUNT=4",
        &["2026-01-01T09:15:30Z","2026-01-01T11:00:30Z","2026-01-01T11:15:30Z","2026-01-02T09:00:30Z"]);
    check("DTSTART:20260101T235930Z\nRRULE:FREQ=MINUTELY;INTERVAL=7;BYMINUTE=6,59;BYSECOND=0,30;COUNT=3",
        &["2026-01-01T23:59:30Z","2026-01-02T00:06:00Z","2026-01-02T00:06:30Z"]);
    check(
        "DTSTART:20260101T235959Z\nRRULE:FREQ=SECONDLY;INTERVAL=7;BYSECOND=6,13,59;COUNT=3",
        &[
            "2026-01-01T23:59:59Z",
            "2026-01-02T00:00:06Z",
            "2026-01-02T00:00:13Z",
        ],
    );
    check("DTSTART:20260101T090000Z\nRRULE:FREQ=DAILY;BYDAY=TH;BYMONTH=1,2;BYMONTHDAY=1,8;BYHOUR=9,12;COUNT=3\nRDATE:20260101T100000Z\nEXDATE:20260101T120000Z",
        &["2026-01-01T09:00:00Z","2026-01-01T10:00:00Z","2026-01-08T09:00:00Z"]);
    check(
        "DTSTART:20260101T090000Z\nRRULE:FREQ=MONTHLY;BYHOUR=9,12;BYSETPOS=-2;COUNT=2",
        &["2026-01-01T09:00:00Z", "2026-02-01T09:00:00Z"],
    );
    check(
        "DTSTART:20260101T090000Z\nRRULE:FREQ=YEARLY;BYMONTH=1,6;BYDAY=1TH;BYHOUR=9,14;COUNT=3",
        &[
            "2026-01-01T09:00:00Z",
            "2026-01-01T14:00:00Z",
            "2026-06-04T09:00:00Z",
        ],
    );
}

#[test]
fn clock_rank_ignores_missing_labels_and_late_copies() {
    check("DTSTART;TZID=America/New_York:20260208T033000\nRRULE:FREQ=MONTHLY;BYDAY=SU;BYHOUR=2,3;BYSETPOS=4;COUNT=3",
        &["2026-02-08T08:30:00Z","2026-03-15T06:30:00Z","2026-04-12T07:30:00Z"]);
    check(
        "DTSTART;TZID=America/New_York:20261101T013000\nRRULE:FREQ=HOURLY;BYMINUTE=0,30;COUNT=2",
        &["2026-11-01T05:30:00Z", "2026-11-01T07:00:00Z"],
    );
    check(
        "DTSTART;TZID=Pacific/Apia:20111229T230000\nRRULE:FREQ=DAILY;BYHOUR=1,23;COUNT=3",
        &[
            "2011-12-30T09:00:00Z",
            "2011-12-30T11:00:00Z",
            "2011-12-31T09:00:00Z",
        ],
    );
}

#[test]
fn reject_bad_clock_lists() {
    for part in [
        "BYHOUR=0,24",
        "BYMINUTE=1,01",
        "BYSECOND=0,60",
        "BYHOUR=+0",
        "BYMINUTE=-1",
        "BYHOUR=000",
        "BYSECOND=0,",
        "BYHOUR=1",
        "BYDAY=1TH",
    ] {
        let source = format!("DTSTART:20260101T000000Z\nRRULE:FREQ=DAILY;{part}");
        assert!(Plan::compile(&source).is_err(), "{part}");
    }
}

#[test]
fn sparse_second_intersections_keep_phase_through_midnight() {
    let start = timestamp("2000-01-01T00:00:00Z").unwrap();
    for (interval, selector, step) in [(61, "0", 3660), (9999, "0", 199980), (7, "0,30", 210)] {
        let source = format!("DTSTART:20000101T000000Z\nRRULE:FREQ=SECONDLY;INTERVAL={interval};BYSECOND={selector};COUNT=1000000");
        let p = Plan::compile(&source).unwrap();
        let cursor = timestamp("2099-01-01T00:00:00Z").unwrap();
        let index = (cursor - start).num_seconds() / step + 1;
        let want = (index < 1000000).then_some(start + chrono::Duration::seconds(index * step));
        assert_eq!(p.next_after(cursor).unwrap(), want);
    }
}
