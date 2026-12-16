"""Executable acceptance examples for the schedule evaluation contract."""
import json
import subprocess

START = "2026-01-01T00:00:00Z"
FOLD = {"cronString": ["30 1 * * *"], "timezoneName": "America/New_York"}
MINUTE = {"interval": [{"interval": "60s"}]}
cases = []


def expect(name, spec, result, after=START, count=1, seed=""):
    cases.append((name, dict(spec=spec, after=after, count=count, seed=seed), result))


def times(*values):
    return [dict(Nominal=t, Next=t, ComputeLimitWarning=False) for t in values]


expect("gap", {"cronString": ["30 2 * * *"], "timezoneName": "America/New_York"},
       times("2026-03-09T06:30:00Z"), "2026-03-08T05:00:00Z")
expect("fold", FOLD, times("2026-11-01T05:30:00Z", "2026-11-01T06:30:00Z"),
       "2026-11-01T05:00:00Z", 2)
expect("between copies", FOLD, times("2026-11-01T06:30:00Z"), "2026-11-01T05:45:00Z")
expect("half-hour gap", {"cronString": ["15,30 2 * * *"], "timezoneName": "Australia/Lord_Howe"},
       times("2026-10-03T15:30:00Z"), "2026-10-03T15:00:00Z")
expect("phase", {"interval": [{"interval": "60s", "phase": "19s"}]},
       times("1970-01-01T00:00:19Z"), "1970-01-01T00:00:00Z")
expect("fractional lower and inclusive upper", dict(MINUTE, startTime="2026-01-01T00:01:00.000000001Z",
       endTime="2026-01-01T00:02:00Z"), times("2026-01-01T00:02:00Z"), count=2)
expect("union ties", dict(MINUTE, cronString=["* * * * *", "* * * * *"]),
       times("2026-01-01T00:01:00Z", "2026-01-01T00:02:00Z"), count=2)
expect("jitter", dict(MINUTE, jitter="17s"),
       [dict(Nominal="2026-01-01T00:01:00Z", Next="2026-01-01T00:01:07.381Z",
             ComputeLimitWarning=False)], seed="test")
expect("impossible inclusion", {"cronString": ["@daily", "0 0 31 feb *"]}, "invalid_spec")
expect("bad exclusion", dict(MINUTE, excludeCalendar=[{"minute": "60"}]), "invalid_spec")
expect("expired", {"cronString": ["0 0 1 1 * 2025"]}, "no_match")
expect("covered", {"cronString": ["@daily"], "excludeCalendar": [{}]}, "no_match")


def check(executable):
    data = "".join(json.dumps(request) + "\n" for _, request, _ in cases)
    lines = subprocess.check_output([executable], input=data, text=True, timeout=30).splitlines()
    for (name, _, expected), line in zip(cases, lines, strict=True):
        response = json.loads(line)
        actual = response.get("code") if isinstance(response, dict) else response
        if actual != expected:
            raise SystemExit(f"{executable} {name}: got {actual!r}, expected {expected!r}")
    print(f"{executable} passed {len(cases)} Schedule contract cases")


if __name__ == "__main__":
    check("build/schedule")
    check("rust/target/release/temporal-schedule-spec")
