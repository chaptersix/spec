"""Measure JSON/fragment compilation and one numeric successor on a warm plan.

Run make measure-recurrence, or pass a repetition count to this script after
building the three binaries. Each executable verifies its first UTC result.
"""
import csv
import json
from pathlib import Path
import statistics
import subprocess
import sys

DAILY = '{"cronString":["30 2 * * *"],"timezoneName":"America/New_York"}'
RULE = "DTSTART;TZID=America/New_York:20260101T023000\nRRULE:FREQ=DAILY"
ANCHOR = RULE.removesuffix("DAILY")
JAN = "2026-01-02T00:00:00Z"
GAP = "2026-03-08T06:59:59Z"
FAR = "2099-01-02T00:00:00Z"

ALL_TIMES = ";".join(k + "=" + ",".join(map(str, range(n)))
                     for k, n in [("BYHOUR", 24), ("BYMINUTE", 60), ("BYSECOND", 60)])
CASES = {
    "ordinary-default": ("default", DAILY, JAN, "2026-01-02T07:30:00Z"),
    "ordinary-shift": ("shift", DAILY, JAN, "2026-01-02T07:30:00Z"),
    "gap-default": ("default", DAILY, GAP, "2026-03-09T06:30:00Z"),
    "gap-shift": ("shift", DAILY, GAP, "2026-03-08T07:30:00Z"),
    "rrule-ordinary": ("rrule", RULE, JAN, "2026-01-02T07:30:00Z"),
    "rrule-far": ("rrule", RULE, FAR, "2099-01-02T07:30:00Z"),
    "rrule-far-count": ("rrule", RULE + ";COUNT=30000", FAR, "2099-01-02T07:30:00Z"),
    # Last surviving slot. A prefix overestimate cannot decide exhaustion.
    "daily-last": ("rrule", RULE + ";COUNT=26592", FAR, "2099-01-02T07:30:00Z"),
    "weekly-last": ("rrule", ANCHOR + "WEEKLY;BYDAY=MO,TH,SU;COUNT=11356", FAR,
                    "2099-01-04T07:30:00Z"),
    "monthly-last": ("rrule", ANCHOR + "MONTHLY;BYMONTHDAY=1,10,20,-1;COUNT=3496",
                     FAR, "2099-01-10T07:30:00Z"),
    "yearly-last": ("rrule", ANCHOR + "YEARLY;BYMONTH=1,3,5,7,11;BYMONTHDAY=1,10,20,-1;COUNT=1452",
                    FAR, "2099-01-10T07:30:00Z"),
    "ordinal-last": ("rrule", ANCHOR + "MONTHLY;BYDAY=1TH,-1MO;COUNT=1754", FAR,
                     "2099-01-26T07:30:00Z"),
    "secondly-million": ("rrule", ANCHOR + "SECONDLY;COUNT=1000000",
                         "2026-01-12T21:16:38Z", "2026-01-12T21:16:39Z"),
    "secondly-fold": ("rrule", ANCHOR + "SECONDLY",
                      "2026-11-01T06:15:00Z", "2026-11-01T07:00:00Z"),
    "clock-daily": ("rrule", RULE + ";BYHOUR=2,9,17;BYMINUTE=0,30", JAN,
                    "2026-01-02T07:00:00Z"),
    "clock-gap": ("rrule", RULE + ";BYHOUR=2,9,17;BYMINUTE=0,30", GAP,
                  "2026-03-08T13:00:00Z"),
    "clock-fold": ("rrule", ANCHOR + "HOURLY;BYMINUTE=0,30;BYSECOND=0,15",
                   "2026-11-01T06:15:00Z", "2026-11-01T07:00:00Z"),
    "clock-dense": ("rrule", "DTSTART:20000101T000000Z\nRRULE:FREQ=DAILY;COUNT=1000000;" + ALL_TIMES,
                    "2000-01-12T13:46:38Z", "2000-01-12T13:46:39Z"),
    "clock-position": ("rrule", "DTSTART;TZID=America/New_York:20260208T033000\n"
                       "RRULE:FREQ=MONTHLY;BYDAY=SU;BYHOUR=2,3;BYSETPOS=4;COUNT=3",
                       GAP, "2026-03-15T06:30:00Z"),
    "clock-explicit": ("rrule", RULE + ";BYHOUR=2,17;COUNT=3\n"
                       "EXDATE;TZID=America/New_York:20260102T023000\n"
                       "RDATE;TZID=America/New_York:20260102T120000",
                       JAN, "2026-01-02T17:00:00Z"),
    "clock-sparse": ("rrule", "DTSTART:20000101T000000Z\n"
                     "RRULE:FREQ=SECONDLY;INTERVAL=61;BYSECOND=0;COUNT=1000000",
                     "2099-01-01T00:00:00Z", "2099-01-01T00:54:00Z"),
    "clock-irregular": ("rrule", "DTSTART:20000101T000000Z\n"
                        "RRULE:FREQ=SECONDLY;INTERVAL=61;BYSECOND=0,17;COUNT=1000000",
                        "2057-12-27T12:36:16Z", "2057-12-27T12:36:17Z"),
}


def sample(binary, args):
    raw = subprocess.check_output(["build/" + binary, *args], text=True, timeout=90)
    return {op: tuple(map(int, values)) for op, *values in map(str.split, raw.splitlines())}


def main(reps, work=False):
    if reps < 1:
        raise ValueError("expected at least one repetition")
    out = csv.writer(sys.stdout, lineterminator="\n")
    cases = CASES
    columns = ["case", "engine", "operation", "ns", "allocated_bytes", "allocations"]
    if work:
        columns.append("retained_bytes")
        cases = {}
        for row in json.loads(Path("rust/tests/data/work.json").read_text()):
            mode = "default" if row["source"].startswith("{") else "rrule"
            cases[row["name"]] = (mode, row["source"], row["after"], row["want"], "--work")
    out.writerow(columns)
    for case, args in cases.items():
        runs = {"go": [], "rust": []}
        for i in range(reps):
            for engine in (("go", "rust") if i % 2 == 0 else ("rust", "go")):
                runs[engine].append(sample(engine + "-measure-recurrence", args))
        # The instrumented Rust allocator measures bytes and calls separately.
        memory = sample("rust-memory-recurrence", args)
        for engine, samples in runs.items():
            for op in samples[0]:
                if op == "retained":
                    continue
                ns, size, calls = (int(statistics.median(c)) for c in zip(*(s[op] for s in samples)))
                if engine == "rust":
                    _, size, calls = memory[op]
                row = [case, engine, op, ns, size, calls]
                if work:
                    retained = memory["retained"][0] if engine == "rust" else int(
                        statistics.median(run["retained"][0] for run in samples))
                    row.append(retained if op == "first" else "")
                out.writerow(row)
        sys.stdout.flush()


if __name__ == "__main__":
    work = "--work" in sys.argv
    args = [arg for arg in sys.argv[1:] if arg != "--work"]
    main(int(args[0]) if args else 3, work)
