use temporal_schedule_spec::{timestamp, FoldPolicy, Plan};

#[test]
fn select_before_cursor() {
    let raw = r#"{"timezoneName":"America/New_York","cronString":["30 1 * * *"]}"#;
    let after = timestamp("2026-11-01T05:45:00Z").unwrap();
    for (mode, want) in [
        (FoldPolicy::Both, "2026-11-01T06:30:00Z"),
        (FoldPolicy::Earlier, "2026-11-02T06:30:00Z"),
        (FoldPolicy::Later, "2026-11-01T06:30:00Z"),
        (FoldPolicy::Skip, "2026-11-02T06:30:00Z"),
    ] {
        let p = Plan::compile_with_fold(raw, mode).unwrap();
        assert_eq!(p.preview(after, "", 1).unwrap()[0].nominal, want);
    }
}
