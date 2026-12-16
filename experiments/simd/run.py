"""Run from the checkout root, preferably pinned to a single physical core."""
import csv
import json
import subprocess
import sys
from pathlib import Path

START = "2026-01-01T00:00:00Z"
MODES = ["go-scan", "go", "scan", "scalar", "padded", "avx2", "zig", "vector"]


def clock(t):
    return dict(hour=str(t // 3600), minute=str(t // 60 % 60), second=str(t % 60))


def spec(rules, **options):
    return dict(cronString=["@every 1m"], excludeCalendar=rules, **options)


def cases():
    # Same source and cursor as exclude64 in checks/measure.py.
    yield "exclude64", START, spec([dict(hour=str(i // 60), minute=str(i % 60)) for i in range(64)])
    for n in [4, 64, 256, 1024, 2048]:
        yield f"miss{n}", START, spec([clock(3600+i) for i in range(n)])
    for n in [64, 256, 1024]:
        # The final 32 rules cover each of the first 32 candidates.
        yield f"tail{n}", START, spec([clock(7200+i) for i in range(n-32)] +
                                     [clock(i*60) for i in range(1, 33)])
    yield "fold257", "2026-11-01T04:59:59.999Z", spec(
        [dict(clock(i), year="2025") for i in range(256)] + [dict(clock(3600), year="2026")],
        timezoneName="America/New_York", jitter="90s")


def extra_checks():
    # The last rule rejects New Year's Day in the weekly UTC fast path.
    yield "weekly257", "2025-12-31T23:59:59.999Z", dict(
        cronString=["0 0 0 * * 4 *"], jitter="90s", excludeCalendar=[
            dict(clock(0), year="2025") for _ in range(256)
        ] + [dict(clock(0), year="2026", month="1", dayOfMonth="1")])
    for count in [1, 7, 8, 63, 65, 127, 128, 129, 191, 192, 193, 255, 257, 513]:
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


def run(mode, path, start, check=False, memory=False):
    if mode.startswith("go"):
        cmd = ["build/simd-" + mode, path, start]
    else:
        cmd = ["build/simd-memory" if memory else "build/simd", path, start, mode]
    if check:
        cmd.append("check")
    output = subprocess.check_output(cmd, text=True, timeout=60)
    if check:
        return json.loads(output)
    return {k: values for k, *values in (line.split() for line in output.splitlines())}


def verify(case):
    name, start, source = case
    path = Path("build") / f"simd-{name}.json"
    path.write_text(json.dumps(source, separators=(",", ":")))
    ref = run("scan", path, start, check=True)
    assert len(ref) == 100
    for mode in MODES:
        rows = run(mode, path, start, check=True)
        if ref != rows:
            i = next(i for i in range(100) if ref[i] != rows[i])
            raise ValueError((name, mode, i, ref[i], rows[i]))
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
    print(f"Verified {len(tests)+len(checks)} cases × 100 events × {len(MODES)} modes", file=sys.stderr)
    if "--check" in sys.argv:
        return
    out = csv.writer(sys.stdout, lineterminator="\n")
    out.writerow("case,trial,mode,compile_ns,seek_ns,compile_bytes,seek_bytes,live_bytes".split(","))
    for name, start, path in tests:
        memory = {m:run(m,path,start,memory=True) for m in MODES if not m.startswith("go")}
        for trial in range(5):
            modes = MODES[trial:] + MODES[:trial]
            for mode in (modes if trial%2==0 else reversed(modes)):
                t = run(mode,path,start)
                a = memory.get(mode,t)
                out.writerow([name,trial,mode,t["compile"][0],t["seek"][0],
                              a["compile"][1],a["seek"][1],a["retained"][0]])
            sys.stdout.flush()
        print(name,file=sys.stderr)


if __name__ == "__main__":
    main()
