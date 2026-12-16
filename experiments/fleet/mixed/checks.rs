use super::*;

// Same Quint projections and millisecond oracle as planner_trace_test.go.
pub fn run() {
    let traces: Vec<Vec<serde_json::Value>> =
        serde_json::from_str(include_str!("../../../testdata/planner.json")).unwrap();
    let base = ns("2026-01-01T00:00:00Z");
    let tick = |n: i64| base + n * SEC;
    let event = |n: i64| Event {
        nominal: tick(n),
        actual: base
            + 1_000_000
                * match n {
                    0 => 2584,
                    5 => 7237,
                    8 => 11968,
                    1 => 3651,
                    4 => 5004,
                    6 => 8089,
                    9 => 12485,
                    _ => panic!(),
                },
        warning: 0,
    };
    let specs=[
        Plan::compile(r#"{"cronString":["0,3,5,8 0 0 1 1 * 2026"],"excludeCalendar":[{"second":"3"}],"jitter":"4s"}"#).unwrap(),
        Plan::compile(r#"{"cronString":["1,4,6,9 0 0 1 1 * 2026"],"jitter":"4s"}"#).unwrap()
    ];
    for (zig, slots) in [(false, 0), (false, 4), (true, 4)] {
        for trace in &traces {
            let mut plans = specs.each_ref().map(|p| Cache::new(p, slots));
            let mut owner = Owner {
                cursor: tick(-1),
                revision: 0,
                seed: *b"653\0\0\0\0\0",
            };
            let mut accepted = 0;
            let mut last = -1;
            let mut pending = vec![];
            for state in trace {
                let number = |key: &str| state[key].as_i64().unwrap();
                let now = tick(number("now"));
                let through = now + SEC - 1;
                let before = owner;
                let op = state["op"].as_str().unwrap();
                let mut out = [Event::default(); 5];
                match op {
                    "init" => (),
                    "change" => owner.update(zig, 1 - owner.revision, now),
                    "patch" => owner.update(zig, owner.revision, now),
                    "restore" => plans = specs.each_ref().map(|p| Cache::new(p, slots)),
                    "wake" | "abort" | "retry" => {
                        let want = pending
                            .first()
                            .copied()
                            .map(event)
                            .filter(|e| e.actual <= through);
                        let n = owner
                            .page(&mut plans, zig, false, through, &mut out[..1])
                            .unwrap();
                        assert_eq!(&out[..n], want.as_slice());
                        if op == "abort" {
                            owner = before
                        } else if let Some(e) = want {
                            accepted += 1;
                            last = (e.actual - base) / SEC;
                            assert_eq!(owner.cursor, e.actual);
                        }
                    }
                    _ => panic!(),
                }
                pending = state["pending"]
                    .as_array()
                    .unwrap()
                    .iter()
                    .map(|x| x.as_i64().unwrap())
                    .collect();
                let expected: Vec<_> = pending
                    .iter()
                    .copied()
                    .map(event)
                    .filter(|e| e.actual > through)
                    .collect();
                let saved = owner;
                let n = owner
                    .page(&mut plans, zig, true, through, &mut out)
                    .unwrap();
                assert_eq!(saved, owner);
                assert_eq!(&out[..n], expected);
                assert_eq!(
                    (
                        owner.revision as i64,
                        accepted,
                        last,
                        (owner.cursor - base).div_euclid(SEC)
                    ),
                    (
                        number("revision"),
                        number("accepted"),
                        number("last"),
                        number("checkpoint")
                    )
                );
            }
        }
    }
    for case in ["utc", "gap", "fold", "jitter", "exclude", "union", "mixed"] {
        let s = fixture(case, 0);
        let p = Plan::compile(&s).unwrap();
        let mut cached = Cache::new(&p, 4);
        let start = ns(if case == "gap" {
            "2026-03-08T05:59:59Z"
        } else {
            "2026-11-01T04:59:59Z"
        });
        for i in 0..200 {
            let after = DateTime::from_timestamp_nanos(start + (i * 7919 % 1000) * SEC + 123);
            let seed = format!("owner-{i}");
            let expected = p.occurrences(after, &seed).next().unwrap().unwrap();
            assert_eq!(cached.seek(after, &seed).unwrap(), Some(expected));
        }
    }
    // Compare entire pages (including both sides of a fold) with a
    // persistent iterator, independent of the page implementation.
    for (case, start) in [
        ("gap", "2026-03-08T05:59:59Z"),
        ("fold", "2026-11-01T04:59:59Z"),
        ("mixed", "2026-11-01T04:59:59Z"),
        ("exclude", "2026-11-01T04:59:59Z"),
    ] {
        let source = fixture(case, 0);
        let plan = Plan::compile(&source).unwrap();
        let expected: Vec<_> = plan
            .occurrences(timestamp(start).unwrap(), "12345678")
            .take(8)
            .map(|row| {
                let e = row.unwrap();
                Event {
                    nominal: e.nominal.timestamp_nanos_opt().unwrap(),
                    actual: e.next.timestamp_nanos_opt().unwrap(),
                    warning: e.compute_limit_warning as u8,
                }
            })
            .collect();
        match case {
            "gap" => assert_eq!(expected[1].nominal, ns("2026-03-09T05:00:00Z")),
            "fold" => assert_eq!(expected[1].nominal, ns("2026-11-01T06:00:00Z")),
            "exclude" => assert_eq!(expected[0].nominal, ns("2026-11-01T05:00:10Z")),
            "mixed" => {
                assert_eq!(expected[0].nominal, ns("2026-11-01T05:30:00Z"));
                assert!(expected[0].actual < expected[0].nominal + 60 * SEC);
                assert_eq!(expected[1].nominal, ns("2026-11-01T06:30:00Z"));
            }
            _ => unreachable!(),
        }
        for zig in [false, true] {
            let mut plans = [Cache::new(&plan, 4)];
            let mut owner = Owner {
                revision: 0,
                cursor: ns(start),
                seed: *b"12345678",
            };
            let mut out = [Event::default(); 8];
            assert_eq!(
                owner
                    .page(&mut plans, zig, false, expected[7].actual, &mut out)
                    .unwrap(),
                8
            );
            assert_eq!(out.as_slice(), expected);
            let saved = owner;
            owner.update(zig, 1, ns(start));
            assert_eq!(owner.cursor, saved.cursor);
        }
    }
    eprintln!(
        "{} planner traces passed on all three paths, including exact jitter and pending events",
        traces.len()
    );
}
