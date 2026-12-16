"""Run from the checkout root, preferably pinned to a single physical core."""
import csv
import json
import subprocess
import sys
from pathlib import Path

START = "2026-01-01T00:00:00Z"
MODES = ["stock","control","avx2","avx512"]


def clock(t):
    return dict(hour=str(t // 3600), minute=str(t // 60 % 60), second=str(t % 60))


def spec(rules, **options):
    return dict(cronString=["@every 1m"], excludeCalendar=rules, **options)


def cases():
    # Same source and cursor as exclude64 in checks/measure.py.
    yield "exclude64", START, spec([dict(hour=str(i // 60), minute=str(i % 60)) for i in range(64)])
    for n in [4, 64, 256, 512, 1024, 2048]:
        yield f"miss{n}", START, spec([clock(3600+i) for i in range(n)])
    for n in [64, 256, 1024]:
        # The final 32 rules cover each of the first 32 candidates.
        yield f"tail{n}", START, spec([clock(7200+i) for i in range(n-32)] +
                                     [clock(i*60) for i in range(1, 33)])
    yield "early1024", START, spec([clock(i*60) for i in range(1,33)] + [clock(7200+i) for i in range(992)])
    yield "fold257", "2026-11-01T04:59:59.999Z", spec(
        [dict(clock(i), year="2025") for i in range(256)] + [dict(clock(3600), year="2026")],
        timezoneName="America/New_York", jitter="90s")


def extra_checks():
    # The last rule rejects New Year's Day in the weekly UTC fast path.
    yield "weekly257", "2025-12-31T23:59:59.999Z", dict(
        cronString=["0 0 0 * * 4 *"], jitter="90s", excludeCalendar=[
            dict(clock(0), year="2025") for _ in range(256)
        ] + [dict(clock(0), year="2026", month="1", dayOfMonth="1")])
    for count in [1, 7, 8, 63, 65, 127, 128, 129, 191, 192, 193, 255, 257, 511, 512, 513, 1023, 1024, 1025]:
        # Same clock time on the wrong weekday, month or year must not leak bits.
        rules = [dict(clock(60), **[{"dayOfWeek":"5"}, {"month":"2"}, {"year":"2025"}][i%3])
                 for i in range(count-1)] + [clock(60)]
        yield f"lane{count}", START, spec(rules)
    yield "before2000", "1999-01-01T00:00:00Z", spec([dict(clock(60), year="2000-2100"), clock(120)])
    yield "blackout", "2025-12-31T23:59:59Z", dict(
        interval=[dict(interval="1s")],
        excludeCalendar=[dict(dayOfMonth="1", hour="*", minute="*", second="*")])
    yield "years", START, dict(cronString=["* * * * * * *"], excludeCalendar=[
        dict(hour="*", minute="*", second="*", year="2000-2099")])


def run(mode, path, start, check=False):
    cmd = ["build/seek-" + mode, path, start]
    if check:
        cmd.append("check")
    output = subprocess.check_output(cmd, text=True, timeout=60)
    if check:
        return json.loads(output)
    return {k: values for k, *values in (line.split() for line in output.splitlines())}


def verify(case):
    name, start, source = case
    path = Path("build") / f"go-{name}.json"
    path.write_text(json.dumps(source, separators=(",", ":")))
    ref = run("stock", path, start, check=True)
    assert len(ref) == 356
    for mode in MODES[1:]:
        rows = run(mode, path, start, check=True)
        if ref != rows:
            raise ValueError((name, mode))
    if name == "weekly257":
        assert ref[0]["Nominal"] == "2026-01-08T00:00:00Z"
    if name.startswith("lane"):
        assert ref[0]["Next"] == "2026-01-01T00:02:00Z"
    if name in ("years", "blackout"):
        assert ref[0]["ComputeLimitWarning"] and not ref[1]["ComputeLimitWarning"]
    return name, start, path


def main():
    tests = [verify(case) for case in cases()]
    checks = [verify(case) for case in extra_checks()]
    print(f"Verified {len(tests)+len(checks)} cases × 356 events × {len(MODES)} modes", file=sys.stderr)
    if "--check" in sys.argv:
        return
    out = csv.writer(sys.stdout, lineterminator="\n")
    out.writerow("case,trial,mode,compile_ns,seek_ns,rotate_ns,compile_bytes,seek_bytes,rotate_bytes,live_bytes".split(","))
    for name, start, path in tests:
        for trial in range(5):
            modes = MODES[trial%4:] + MODES[:trial%4]
            for mode in modes:
                t = run(mode,path,start)
                out.writerow([name,trial,mode,t["compile"][0],t["seek"][0],t["rotate"][0],
                              t["compile"][1],t["seek"][1],t["rotate"][1],t["retained"][0]])
            sys.stdout.flush()
        print(name,file=sys.stderr)


if __name__ == "__main__":
    main()
