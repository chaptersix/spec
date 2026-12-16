"""Differential native admission, dense exclusions and jitter around UTC midnight."""
from datetime import datetime, timedelta
import json
import subprocess

from parity import GO, RUST, batch, request
from recurrence import UTC, generated_args, stamp, trial_rngs

START = datetime(2026, 1, 1, tzinfo=UTC)
SECOND = timedelta(seconds=1)


def cases(args):
    for rng in trial_rngs(args):
        month = rng.choice((2, 4, 6, 9, 11))
        impossible = dict(month=str(month), dayOfMonth="31", year=str(rng.randint(2000, 2100)))
        yield request(dict(calendar=[impossible])), "invalid_spec"

        # Reject almost every second using two overlapping masks. A bounded
        # window makes exhaustive enumeration cheap even with zero survivors.
        left = rng.randint(24, 35)
        right = rng.randint(54, 59)
        low = rng.randint(0, 3)
        excluded = [dict(hour="*", minute="*", second=f"{a}-{b}")
                    for a, b in [(low, left), (left - 1, right)]]
        end = rng.randint(60, 240)
        offset = rng.randrange(end)
        spec = dict(interval=[dict(interval="1s")], excludeCalendar=excluded,
                    endTime=stamp(START + end * SECOND), jitter=f"{rng.randrange(10)}s")
        cursor = START + timedelta(seconds=offset, microseconds=rng.randint(1, 999999))
        q = request(spec, stamp(cursor), rng.randint(2, 20), str(rng.getrandbits(64)))
        want = [(START + i * SECOND, False) for i in range(offset + 1, end + 1)
                if not low <= i % 60 <= right]
        yield q, want[:q["count"]]

    # A union of sources still has one raw instant per second. The second
    # full-day exclusion starts exactly where the first one ends.
    midnight = START + 2 * 86400 * SECOND
    masks = [dict(dayOfMonth=str(day), hour="*", minute="*", second="*") for day in (1, 2)]
    spec = dict(interval=[dict(interval="1s")], cronString=["@hourly"], jitter="5s",
                excludeCalendar=masks, endTime=stamp(midnight + SECOND))
    yield request(spec, stamp(START)), [(midnight, True), (midnight + SECOND, False)]
    for rejected in (86399, 86400):
        spec = dict(interval=[dict(interval="1s")], endTime=stamp(START + 86400 * SECOND),
                    excludeCalendar=[dict(dayOfMonth="1", hour="*", minute="*", second="*")])
        yield request(spec, stamp(START + (86399 - rejected) * SECOND)), [
            (START + 86400 * SECOND, rejected >= 86400)]


def verify(spec, invalid):
    raw = (" \r\n" + json.dumps(spec, indent=1) + "\r\n").encode()
    for cmd in (["build/verify"], [RUST, "verify"]):
        result = subprocess.run(cmd, input=raw, capture_output=True, timeout=5)
        if invalid:
            assert result.returncode == 1 and not result.stdout, (cmd, spec)
            assert json.loads(result.stderr)["code"] == "invalid_spec", (cmd, spec)
        else:
            assert result.returncode == 0 and result.stdout == raw, (cmd, spec)


def check(args):
    pairs = list(cases(args))
    data = b"".join(json.dumps(q).encode() + b"\n" for q, _ in pairs)
    go, rust = batch(GO, data), batch(RUST, data)
    assert len(go) == len(rust) == len(pairs)
    singles = []
    for (q, want), a, b in zip(pairs, go, rust):
        verify(q["spec"], want == "invalid_spec")
        if not want or want == "invalid_spec":
            assert a["code"] == b["code"] == (want or "no_match"), (q, a, b)
            continue
        assert a == b and len(a) == len(want), (q, a, b, want)
        cursor = q["after"]
        for row, (nominal, warned) in zip(a, want):
            assert row["Nominal"] == stamp(nominal), (q, row, nominal)
            assert row["ComputeLimitWarning"] is warned, (q, row)
            actual = datetime.fromisoformat(row["Next"].replace("Z", "+00:00"))
            # The next raw tick bounds jitter even when it is excluded.
            assert nominal <= actual < nominal + SECOND, (q, row)
            if q["spec"].get("jitter", "0s") == "0s":
                assert actual == nominal, (q, row)
            singles.append((dict(q, after=cursor, count=1), [row]))
            cursor = row["Next"]
        if len(a) < q["count"]:
            singles.append((dict(q, after=cursor, count=1), "no_match"))
    data = b"".join(json.dumps(q).encode() + b"\n" for q, _ in singles)
    for engine in (GO, RUST):
        rows = batch(engine, data)
        assert len(rows) == len(singles)
        for (q, want), result in zip(singles, rows):
            got = result["code"] if isinstance(result, dict) else result
            assert got == want, (engine, q, got, want)
    print(f"native seed {args.seed}: {len(pairs)} specs, {len(singles)} single lookups per engine")


if __name__ == "__main__":
    check(generated_args())
