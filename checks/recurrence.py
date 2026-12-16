"""Check both binaries against UTC dateutil expansions and independent local-zone vectors."""
from datetime import datetime, timedelta, timezone
from pathlib import Path
import argparse
import calendar
import json
import random
import subprocess
from tempfile import TemporaryFile
from zoneinfo import ZoneInfo

UTC = timezone.utc
DAY = timedelta(days=1)


def stamp(t):
    return t.astimezone(UTC).isoformat().replace("+00:00", "Z")


def basic(t):
    return t.strftime("%Y%m%dT%H%M%S")


def check(label, cases):
    pairs = list(cases)
    data = "".join(json.dumps(q) + "\n" for q, _ in pairs)
    for engine in ("go", "rust"):
        driver = "build/" + engine + "-recurrence"
        verify(engine, [driver], pairs, data, label)
        rules = [(q, want) for q, want in pairs if "ical" in q]
        if rules:
            verify(engine + " single", [driver, "--single"], rules,
                   "".join(json.dumps(q) + "\n" for q, _ in rules), label)
    print(f"{label}: {len(pairs)} cases per engine")


def verify(engine, command, pairs, data, label):
    # Stream completed rows to disk so a crashed or timed-out batch retains
    # the first pending request and all earlier results.
    with TemporaryFile(mode="w+t") as output:
        try:
            subprocess.run(command, input=data, stdout=output, check=True,
                           text=True, timeout=90)
        except (subprocess.TimeoutExpired, subprocess.CalledProcessError) as error:
            output.seek(0)
            completed = sum(1 for line in output if line.endswith("\n"))
            if completed < len(pairs):
                failure(label, engine, *pairs[completed], str(error))
            raise
        output.seek(0)
        lines = output.read().splitlines()
    if len(lines) != len(pairs):
        raise ValueError(f"{engine} returned {len(lines)} rows for {len(pairs)} requests")
    for (request, want), line in zip(pairs, lines):
        result = json.loads(line)
        got = result.get("code") if isinstance(result, dict) else result
        if got != want:
            failure(label, engine, request, want, result)


def failure(label, engine, request, want, result):
    replay = json.dumps([request, want], ensure_ascii=True)
    raise ValueError(f"{label}, {engine} returned {result!r}. "
                     f"Replay with checks/recurrence.py --replay - and this input:\n{replay}")


def generated_args(*, transitions=False):
    parser = argparse.ArgumentParser()
    if transitions:
        parser.add_argument("--transitions", action="store_true")
    parser.add_argument("--seed", type=lambda s: int(s, 0), default=554512)
    parser.add_argument("--trials", type=int, default=None,
                        help="run only the generated cases with this many trials")
    parser.add_argument("--trial", type=int, help="replay one generated trial")
    if transitions:
        parser.add_argument("--replay", type=argparse.FileType("r"),
                            help="read one [request, expected] JSON pair from a file or stdin")
    args = parser.parse_args()
    if ((args.trials is not None and args.trials < 1) or
            (args.trial is not None and args.trial < 0)):
        parser.error("trials must be positive and trial must be nonnegative")
    return args


def trial_rngs(args):
    indices = [args.trial] if args.trial is not None else range(args.trials or 48)
    for trial in indices:
        yield random.Random(f"{args.seed}:{trial}")


def first(label, zone):
    instant = label.replace(tzinfo=zone, fold=0).astimezone(UTC)
    if instant.astimezone(zone).replace(tzinfo=None) == label:
        return instant


def generated_pages(rng, zone, anchor, rule, labels):
    # Apply explicit sets after COUNT. The first explicit date also occurs
    # in the rule and both explicit sets, and the last extra extends past it.
    tzid = f";TZID={zone.key}" if zone else ""
    suffix = "" if zone else "Z"
    dates = [labels[0], labels[rng.randrange(len(labels))], labels[-1] + DAY * 8]
    excludes = set(rng.sample(labels, rng.randrange(1, len(labels))))
    excludes.add(labels[0])

    def format_date(t):
        return basic(t) + suffix

    text = "\n".join([
        f"DTSTART{tzid}:{format_date(anchor)}",
        f"RRULE:{rule};COUNT={len(labels)}",
        f"RDATE{tzid}:" + ",".join(map(format_date, dates)),
        f"EXDATE{tzid}:" + ",".join(map(format_date, sorted(excludes))),
    ])
    if rng.randrange(2):
        text = text.replace("\n", "\r\n") + "\r\n"

    def resolve(t):
        return first(t, zone) if zone else t.replace(tzinfo=UTC)

    seq = sorted(map(resolve, (set(labels) | set(dates)) - excludes))
    last_rule = resolve(labels[-1])
    assert all(seq) and last_rule
    fractional = timedelta(microseconds=rng.randrange(1, 1000000))
    # Probe the boundary without any explicit dates masking exhaustion.
    plain = "\n".join(text.splitlines()[:2])
    before = stamp(resolve(anchor) - fractional)
    yield dict(ical=plain, after=before, count=100), [stamp(resolve(t)) for t in labels]
    # Mutate the synchronized fragment so each malformed case has a
    # known-good counterpart with the same phase, zone and selectors.
    invalid = rng.choice((
        plain + ";COUNT=1",
        plain + ";BYSECOND=60",
        plain.replace("FREQ=", "freq="),
        plain.replace(";COUNT=", ";COUNT=-"),
        plain + "\nEXDATE" + tzid + ":20260230T000000" + suffix,
    ))
    yield dict(ical=invalid, after=before, count=1), "invalid_spec"
    for cursor in (last_rule - fractional, last_rule):
        expected = [stamp(last_rule)] if cursor < last_rule else "no_match"
        yield dict(ical=plain, after=stamp(cursor), count=2), expected
    for cursor in sorted({resolve(anchor) - fractional, last_rule - fractional,
                          last_rule + fractional, seq[-1] - fractional,
                          seq[-1], seq[-1] + fractional}):
        size = rng.choice((1, 2, 5, 100))
        expected = [stamp(t) for t in seq if t > cursor][:size]
        yield dict(ical=text, after=stamp(cursor), count=size), expected or "no_match"


def generated(args):
    zone = ZoneInfo("America/New_York")
    for rng in trial_rngs(args):
        # Enumerate all selected weekend labels before choosing a position.
        # February supplies a matching anchor, while March crosses the gap.
        positions = (-9, -4, -1, 2, 3, 4, 5, 6, 7, 9)
        pos = rng.choice(positions)
        minute = rng.randrange(60)
        months = rng.randint(2, 6)
        labels = []
        for month in range(2, 2 + months):
            possible = []
            for day in range(1, calendar.monthrange(2026, month)[1] + 1):
                for hour in (1, 2, 3):
                    label = datetime(2026, month, day, hour, minute)
                    if label.weekday() in (5, 6) and first(label, zone):
                        possible.append(label)
            labels.append(possible[pos - 1 if pos > 0 else pos])
        rule = f"FREQ=MONTHLY;BYDAY=SA,SU;BYHOUR=1,2,3;BYMINUTE={minute};BYSETPOS={pos}"
        yield from generated_pages(rng, zone, labels[0], rule, labels)

    # The accepted fragment length is inclusive. Each extra property is
    # syntactically valid, so crossing this boundary isolates the size check.
    base = "DTSTART:20260101T000000Z\nRRULE:FREQ=DAILY;COUNT=1"
    line = "\nRDATE:20260101T000000Z"
    fragment = base + line * ((16384 - len(base)) // len(line))
    fragment = fragment.replace("\n", "\r\n", 16384 - len(fragment))
    assert len(fragment) == 16384
    for invalid_text in (
        fragment + "\n",
        base + "\nRRULE:FREQ=DAILY",
        base + "\r\n\r\nRDATE:20260102T000000Z",
        base + "\nRDATE:20260229T000000Z",
        base.replace("COUNT=1", "COUNT=1000001"),
        base.replace("COUNT=1", "INTERVAL=10000"),
        base.replace("COUNT=1", "COUNT=1;BYSETPOS=1"),
        base.replace("COUNT=1", "COUNT=1;UNTIL=20261231T000000Z"),
        base.replace("DAILY", "DAIL\u0178"),
    ):
        yield dict(ical=invalid_text, after="2025-12-31T23:59:59Z", count=2), "invalid_spec"
    yield dict(ical=fragment, after="2025-12-31T23:59:59Z", count=2), ["2026-01-01T00:00:00Z"]


def utc_cases():
    from dateutil.rrule import rrulestr
    rng = random.Random(5545)
    for i in range(300):
        start = datetime(2001, 1, 1, 9, 15, tzinfo=UTC) + DAY * rng.randrange(7200)
        kind = ["DAILY", "WEEKLY", "MONTHLY", "YEARLY", "MONTHLY"][i % 5]
        rule = f"FREQ={kind};INTERVAL={rng.randint(1, 3)};COUNT={rng.randint(3, 20)}"
        if i % 5 == 4:
            start = (start.replace(day=28) + DAY * 5).replace(day=1) - DAY
            while start.weekday() >= 5:
                start -= DAY
            rule += ";BYDAY=MO,TU,WE,TH,FR;BYSETPOS=-1"
        if kind == "WEEKLY":
            rule += ";BYDAY=" + ",".join(sorted({"MO", "FR", ("MO","TU","WE","TH","FR","SA","SU")[start.weekday()]}))
        text = f"DTSTART:{basic(start)}Z\nRRULE:{rule}"
        if i % 2:
            text += f"\nRDATE:{basic(start + DAY)}Z\nEXDATE:{basic(start)}Z"
        seq = list(rrulestr(text))
        cursor = rng.choice([start - DAY, start, seq[len(seq) // 2], seq[-1]])
        count = rng.choice([1, 3, 20])
        want = [stamp(t) for t in seq if t > cursor][:count]
        yield dict(ical=text, after=stamp(cursor), count=count), want or "no_match"


def local_cases():
    # Relative to a UTC transition, choose a label in the middle of the
    # missing/repeated region. Enumerate its valid UTC copies by round trip.
    transitions = {tuple(row.split()[:2]) for row in Path("transition_cases.txt").read_text().splitlines()}
    if not transitions:
        raise ValueError("empty transition corpus")
    for name, second in sorted(transitions):
        zone = ZoneInfo(name)
        at = datetime.fromtimestamp(int(second), UTC)
        offsets = [(at + timedelta(seconds=s)).astimezone(zone).utcoffset() for s in (-1, 0)]
        label = at.replace(tzinfo=None) + sum(offsets, timedelta()) / 2
        copies = sorted({(label-o).replace(tzinfo=UTC) for o in offsets
                         if (label-o).replace(tzinfo=UTC).astimezone(zone).replace(tzinfo=None) == label})
        if len(copies) not in (0, 2):
            raise ValueError((name, label, copies))
        tomorrow = (label + DAY).replace(tzinfo=zone)
        yesterday = (label - DAY).replace(tzinfo=zone)
        # Daily labels on either side are unique for these 2026 transitions.
        spec = {"timezoneName": name, "calendar": [{"hour": str(label.hour),
                "minute": str(label.minute), "second": str(label.second)}]}
        for fold, chosen in [("both", copies), ("earlier", copies[:1]),
                             ("later", copies[-1:]), ("skip", [])]:
            for cursor in [at - timedelta(hours=4), *copies[:1]]:
                want = [stamp(t) for t in chosen if t > cursor] + [stamp(tomorrow)]
                yield dict(spec=spec, fold=fold, after=stamp(cursor), count=len(want)), want
        if not copies:
            for gap, t in [("shift_forward", label.replace(tzinfo=UTC)-offsets[0]),
                           ("shift_backward", label.replace(tzinfo=UTC)-offsets[1]),
                           ("next_valid", at)]:
                for cursor in [t - timedelta(seconds=1), t]:
                    want = ([stamp(t)] if t > cursor else []) + [stamp(tomorrow)]
                    yield dict(spec=spec, fold="later", gap=gap, after=stamp(cursor), count=len(want)), want
        text = f"DTSTART;TZID={name}:{basic(yesterday)}\nRRULE:FREQ=DAILY;COUNT=3"
        seq = [yesterday, *copies[:1], tomorrow, tomorrow + DAY][:3]
        for cursor in [yesterday - DAY, yesterday, *copies[:1]]:
            yield dict(ical=text, after=stamp(cursor), count=4), [stamp(t) for t in seq if t > cursor]


def selectors():
    from dateutil.rrule import rrulestr
    for rule in [
        "WEEKLY;BYDAY=SU,TU;WKST=SU", "WEEKLY;BYDAY=SU,TU;WKST=WE",
        "MONTHLY;BYMONTHDAY=1,-1,31", "MONTHLY;BYMONTH=1,3,6;BYMONTHDAY=1,-2",
        "MONTHLY;BYDAY=TU,FR;BYMONTHDAY=1,2,3,4,5;BYSETPOS=1",
        "MONTHLY;BYMONTHDAY=1,-1;BYSETPOS=1", "YEARLY;BYMONTHDAY=1,-1",
        "YEARLY;BYMONTH=1,2,12", "YEARLY;BYMONTH=1,2;BYMONTHDAY=1,29,-1",
    ]:
        for interval in (1, 2, 3):
            for end in (";COUNT=30", ";UNTIL=20501231T090000Z"):
                text = f"DTSTART:20190101T090000Z\nRRULE:FREQ={rule};INTERVAL={interval}{end}"
                seq = list(rrulestr(text))
                for year in (2018, 2020, 2025, 2049):
                    cursor = datetime(year, 2, 28, 9, tzinfo=UTC)
                    want = [stamp(t) for t in seq if t > cursor][:10]
                    yield dict(ical=text, after=stamp(cursor), count=10), want or "no_match"


def gaps():
    base = dict(timezoneName="America/New_York", cronString=["15,45 2 * * *", "15 3 * * *"],
                interval=[dict(interval="3600s", phase="900s")], endTime="2026-03-08T08:00:00Z")
    for gap, minutes in [("skip", [15, 75]), ("shift_forward", [15, 75, 105]),
                         ("shift_backward", [15, 45, 75]), ("next_valid", [15, 60, 75])]:
        start = datetime(2026, 3, 8, 6, tzinfo=UTC)
        yield dict(spec=base, fold="both", gap=gap, after=stamp(start), count=5), [
            stamp(start + timedelta(minutes=m)) for m in minutes]
    yield dict(spec=base, fold="both", gap="unknown", after=stamp(start), count=1), "invalid_spec"
    for name, cron, cursor, want in [
        ("Pacific/Apia", "0 12 30 12 *", "2011-12-29T23:00:00Z", "2011-12-30T22:00:00Z"),
        ("Europe/Dublin", "30 1 * * *", "2050-03-27T00:00:00Z", "2050-03-27T01:30:00Z"),
    ]:
        yield dict(spec=dict(timezoneName=name, cronString=[cron]), fold="both",
                   gap="shift_forward", after=cursor, count=1), [want]
    # The seek can safely overestimate prior COUNT consumption only if
    # it retries when a missing day could change exhaustion.
    for n in (2, 3, 4, 100):
        for d in (8, 9, 10):
            text = f"DTSTART;TZID=America/New_York:20260307T023000\nRRULE:FREQ=DAILY;COUNT={n}"
            seq = [f"2026-03-{day:02d}T06:30:00Z" for day in range(max(d, 9), min(14, 8+n))]
            yield dict(ical=text, after=f"2026-03-{d:02d}T00:00:00Z", count=3), seq[:3] or "no_match"


def edge_cases():
    yield dict(ical="DTSTART:20260101T000000Z\nRRULE:FREQ=DAILY;COUNT=1",
               after="0001-01-01T00:00:00Z", count=1), ["2026-01-01T00:00:00Z"]
    yield dict(ical="DTSTART:20260101T000000Z\nRRULE:FREQ=DAILY", count=1), "invalid_spec"
    yield dict(spec=dict(cronString=["* * * * * * *"], timezoneName="America/New_York",
                         excludeCalendar=[dict(second="*", minute="*", hour="*", year="2000-2099")]),
               fold="earlier", gap="shift_forward", after="2026-01-01T00:00:00Z", count=1), [
                   "2100-01-01T05:00:00Z"]
    cursor = "2026-01-01T00:00:00Z"
    for bad in ["FREQ=FORTNIGHTLY", "FREQ=DAILY;COUNT=0", "FREQ=DAILY;COUNT=2;UNTIL=20261231T000000Z",
                "FREQ=WEEKLY;BYDAY=MO", "FREQ=MONTHLY;BYDAY=TH;BYSETPOS=0", "FREQ=DAILY;X=Y"]:
        yield dict(ical="DTSTART:20260101T090000Z\nRRULE:"+bad, after=cursor, count=1), "invalid_spec"
    for zone in ["posixrules", "Local", "America//New_York", "Bad/Zone", "America/New_York"]:
        yield dict(ical=f"DTSTART;TZID={zone}:20260308T023000\nRRULE:FREQ=DAILY", after=cursor, count=1), "invalid_spec"
    # A folded interval instant survives the calendar filter, including a tie.
    native = dict(timezoneName="America/New_York",cronString=["30 1 * * *"],
                  interval=[dict(interval="3600s",phase="1800s")])
    yield dict(spec=native,fold="skip",after="2026-11-01T05:00:00Z",count=2), [
        "2026-11-01T05:30:00Z","2026-11-01T06:30:00Z"]
    yield dict(spec=native,fold="unknown",after=cursor,count=1), "invalid_spec"
    yield dict(ical="DTSTART;TZID=America/New_York:20260430T090000\r\nRRULE:FREQ=MONTHLY;BYDAY=MO,TU,WE,TH,FR;BYSETPOS=-1;COUNT=3\r\nEXDATE;TZID=America/New_York:20260529T090000",
               after=cursor,count=3), ["2026-04-30T13:00:00Z", "2026-06-30T13:00:00Z"]


if __name__ == "__main__":
    args = generated_args(transitions=True)
    if args.trial is None and args.trials is None and not args.replay:
        q = dict(spec=dict(cronString=["TZ=Invalid/Zone @every 5s"]), fold="both",
                 after="2026-01-01T00:00:00Z", count=1)
        for engine in ("go", "rust"):
            driver = f"build/{engine}-recurrence"
            verify(engine, [driver, "--portable"], [(q, "invalid_spec")],
                   json.dumps(q) + "\n", "portable native timezone")
            assert subprocess.run([driver, "extra"], input=b"", capture_output=True, timeout=5).returncode
    if args.replay:
        check("replay", [json.load(args.replay)])
    else:
        if args.trials is None and args.trial is None:
            check("edge cases", edge_cases())
            check("UTC dateutil", utc_cases())
            check("selector dateutil", selectors())
            check("gap ordering and COUNT", gaps())
            if args.transitions:
                check("timezone transitions", local_cases())
        check(f"generated calendar (seed {args.seed})", generated(args))
