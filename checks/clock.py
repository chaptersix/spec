"""Check clock-field expansion, phase filtering and rank in both public APIs."""
from datetime import datetime, timedelta
from pathlib import Path
from math import lcm
import random
from zoneinfo import ZoneInfo

from dateutil.rrule import rrulestr

from recurrence import UTC, DAY, basic, check, first, generated_args, generated_pages, stamp, trial_rngs
from seek import pages

SECOND = timedelta(seconds=1)


def utc():
    # Anchor on Thursday, the first day of the year. Include values earlier
    # in the initial bucket to catch accidental counting before DTSTART.
    anchor = datetime(2026, 1, 1, 9, 15, 30, tzinfo=UTC)
    rng = random.Random(554503)
    for freq in ["SECONDLY", "MINUTELY", "HOURLY", "DAILY", "WEEKLY", "MONTHLY", "YEARLY"]:
        for i in range(24):
            fields = [f"FREQ={freq}", f"INTERVAL={rng.choice([1, 2, 3, 7])}"]
            for key, n, value in [("BYHOUR", 24, 9), ("BYMINUTE", 60, 15), ("BYSECOND", 60, 30)]:
                if rng.randrange(3) or key == "BYSECOND":
                    values = sorted({value, 0, n-1, rng.randrange(n)})
                    fields.append(key+"="+",".join(map(str, values)))
            if freq in ["DAILY", "WEEKLY"]:
                fields.append("BYDAY=MO,TH,FR")
            if freq in ["DAILY", "MONTHLY", "YEARLY"]:
                fields.extend(["BYMONTH=1,2,4,12", "BYMONTHDAY=1,15,-1"])
            if freq == "WEEKLY":
                fields.append("WKST=FR")
            fields.append("COUNT=18")
            text = f"DTSTART:{basic(anchor)}Z\nRRULE:"+";".join(fields)
            if i % 2:
                text += "\nRDATE:20260101T091531Z,20260101T091530Z\nEXDATE:20260101T091530Z"
            seq = [t for t in rrulestr(text) if t.year <= 2100]
            yield from pages(text, seq, [anchor-SECOND, seq[0], seq[-2], seq[-1]], size=20)

    for rule in [
        "DAILY;BYHOUR=9,16;BYMINUTE=15,45;BYSECOND=00,30;BYDAY=TH,FR",
        "DAILY;BYMONTHDAY=1,-1;BYMINUTE=15,45",
        "MONTHLY;BYDAY=1TH,-1FR;BYHOUR=7,9;BYSETPOS=2",
        "MONTHLY;BYHOUR=9,17;BYSETPOS=-2",
        "YEARLY;BYDAY=1TH;BYMONTH=1,3;BYSECOND=30,45",
        "HOURLY;BYMINUTE=15,45", "MINUTELY;BYSECOND=0,30",
    ]:
        text = f"DTSTART:{basic(anchor)}Z\nRRULE:FREQ={rule};COUNT=30"
        seq = list(rrulestr(text))
        assert seq[0] == anchor
        yield from pages(text, seq, [anchor-SECOND, anchor, seq[12], seq[-1]], size=30)


def transitions():
    # Enumerate labels in clock order and verify them by UTC round trip.
    # Dateutil by itself may emit imaginary local datetimes.
    corpus = {tuple(row.split()[:2]) for row in Path("transition_cases.txt").read_text().splitlines()}
    if not corpus:
        raise ValueError("empty transition corpus")
    for name, second in sorted(corpus):
        zone = ZoneInfo(name)
        jump = datetime.fromtimestamp(int(second), UTC)
        anchor = (jump - timedelta(hours=4)).astimezone(zone).replace(
            minute=15, second=5, tzinfo=None)
        rule = "HOURLY;BYMINUTE=15,45;BYSECOND=5,30"
        seq = []
        for h in range(12):
            for m in (15, 45):
                for s in (5, 30):
                    label = (anchor + timedelta(hours=h)).replace(minute=m, second=s)
                    if (t := first(label, zone)) is not None:
                        seq.append(t)
        seq = seq[:32]
        text = f"DTSTART;TZID={name}:{basic(anchor)}\nRRULE:FREQ={rule};COUNT=32"
        yield from pages(text, seq, [jump-SECOND, jump, seq[-2], seq[-1]], size=10)


def special():
    # Position spans the entire month. On March 8 one missing clock
    # candidate moves the fourth surviving slot to March 15 at 02:30.
    zone = ZoneInfo("America/New_York")
    labels = [datetime(2026, 2, 8, 3, 30), datetime(2026, 3, 15, 2, 30),
              datetime(2026, 4, 12, 3, 30)]
    text = ("DTSTART;TZID=America/New_York:20260208T033000\n"
            "RRULE:FREQ=MONTHLY;BYDAY=SU;BYHOUR=2,3;BYMINUTE=30;BYSETPOS=4;COUNT=3")
    seq = [first(t, zone) for t in labels]
    yield from pages(text, seq, [seq[0]-DAY, seq[0], seq[1], seq[-1]])

    # All possible fields without materializing a day or month of labels.
    clock = ";".join(k+"="+",".join(map(str, range(n))) for k,n in
                     [("BYHOUR",24),("BYMINUTE",60),("BYSECOND",60)])
    for freq in ["SECONDLY", "MINUTELY", "HOURLY", "DAILY"]:
        text = f"DTSTART:20000101T000000Z\nRRULE:FREQ={freq};{clock};COUNT=1000000"
        last = datetime(2000, 1, 1, tzinfo=UTC) + 999999 * SECOND
        yield from pages(text, [last], [last-SECOND, last])
    # A single selected second, over a century from DTSTART.
    text = "DTSTART:20000101T000000Z\nRRULE:FREQ=SECONDLY;BYHOUR=0;BYMINUTE=0;BYSECOND=0"
    end = datetime(2100, 12, 31, tzinfo=UTC)
    yield from pages(text, [end], [end-SECOND, end])
    for start, rule, expected in [
        ("America/New_York:20260308T015958", "MINUTELY;BYSECOND=0,58;COUNT=3",
         ["2026-03-08T06:59:58Z", "2026-03-08T07:00:00Z", "2026-03-08T07:00:58Z"]),
        ("America/New_York:20261101T013000", "HOURLY;BYMINUTE=0,30;COUNT=3",
         ["2026-11-01T05:30:00Z", "2026-11-01T07:00:00Z", "2026-11-01T07:30:00Z"]),
        ("Pacific/Apia:20111229T230000", "DAILY;BYHOUR=1,23;COUNT=3",
         ["2011-12-30T09:00:00Z", "2011-12-30T11:00:00Z", "2011-12-31T09:00:00Z"]),
        ("America/New_York:20260308T013000", "HOURLY;BYMINUTE=0,30;UNTIL=20260308T070000Z",
         ["2026-03-08T06:30:00Z", "2026-03-08T07:00:00Z"]),
    ]:
        seq = [datetime.fromisoformat(t.replace("Z","+00:00")) for t in expected]
        text = f"DTSTART;TZID={start}\nRRULE:FREQ={rule}"
        yield from pages(text, seq, [seq[0]-SECOND, seq[0], seq[0]+timedelta(minutes=45), seq[-1]])


def phases():
    # Enumerate the base frequency directly. Large, coprime steps cross
    # hour and day boundaries without resetting the phase at midnight.
    for name, anchor in [
        ("America/New_York", datetime(2026, 3, 8, 1, 56, 45)),
        ("Australia/Lord_Howe", datetime(2026, 4, 5, 0, 56, 45)),
        ("Pacific/Apia", datetime(2011, 12, 29, 23, 56, 45)),
    ]:
        zone = ZoneInfo(name)
        for unit, freq in [(1, "SECONDLY"), (60, "MINUTELY"), (3600, "HOURLY")]:
            for step in (7, 37, 61, 127, 9999):
                minutes = (0, 17, 56, 59)
                seconds = (0, 15, 45, 59)
                rule = f"FREQ={freq};INTERVAL={step};BYMINUTE=0,17,56,59;BYSECOND=0,15,45,59"
                text = f"DTSTART;TZID={name}:{basic(anchor)}\nRRULE:{rule};COUNT=17"
                seq = []
                base = anchor
                while len(seq) < 17 and base.year <= 2100:
                    for m in minutes if unit == 3600 else (base.minute,):
                        for s in seconds if unit > 1 else (base.second,):
                            if m not in minutes or s not in seconds:
                                continue
                            w = base.replace(minute=m, second=s)
                            if w >= anchor and (t := first(w, zone)) is not None:
                                seq.append(t)
                    base += timedelta(seconds=step*unit)
                seq = seq[:17]
                yield from pages(text, seq, [seq[0]-SECOND, seq[0], seq[-2], seq[-1]], 20)


def sparse():
    # Only multiples of both 60 and the interval satisfy the selector.
    start = datetime(2000, 1, 1, tzinfo=UTC)
    horizon = datetime(2101, 1, 1, tzinfo=UTC)
    for freq, field, unit in [("SECONDLY", "BYSECOND", 1), ("MINUTELY", "BYMINUTE", 60)]:
        for step in (7, 37, 61, 97, 9999):
            delta = SECOND * (unit * lcm(step, 60))
            bound = min(1000000, (horizon-start-SECOND)//delta+1)
            for n in (bound, 1000000):
                rule = f"FREQ={freq};INTERVAL={step};{field}=0;COUNT={n}"
                text = f"DTSTART:20000101T000000Z\nRRULE:{rule}"
                for cursor in [datetime(2099, 1, 1, tzinfo=UTC),
                               start + (bound-1)*delta - SECOND, start + (bound-1)*delta]:
                    index = (cursor-start)//delta + 1
                    seq = [start + i*delta for i in range(index, min(index+3, n, bound))]
                    yield from pages(text, seq, [cursor], 3)


def cycles():
    # After 60 steps of 61 seconds the second field repeats. The two
    # selected residues land on steps 0 and 17 in every cycle.
    text = ("DTSTART:20000101T000000Z\n"
            "RRULE:FREQ=SECONDLY;INTERVAL=61;BYSECOND=0,17;COUNT=1000000")
    last = datetime(2000, 1, 1, tzinfo=UTC) + SECOND * ((499999*60+17)*61)
    yield from pages(text, [last], [last-SECOND, last, last+DAY])

    # Count on a short independent grid over several cycles. The lost
    # labels during a spring gap extend the final slot.
    for name, anchor in [("America/New_York", datetime(2026, 3, 1, 1, 15)),
                         ("Australia/Lord_Howe", datetime(2026, 9, 24, 1, 15)),
                         ("Pacific/Apia", datetime(2011, 12, 20, 1, 15))]:
        zone = ZoneInfo(name)
        for freq, unit in [("MINUTELY", 60), ("HOURLY", 3600)]:
            text = (f"DTSTART;TZID={zone}:{basic(anchor)}\n"
                    f"RRULE:FREQ={freq};INTERVAL=7;BYMINUTE=15,38;BYSECOND=0,17;COUNT=300")
            seq = []
            base = anchor
            while len(seq) < 300:
                for m in (15, 38) if unit == 3600 else (base.minute,):
                    for s in (0, 17):
                        if m in (15, 38) and (t := first(base.replace(minute=m, second=s), zone)):
                            seq.append(t)
                base += SECOND * (7*unit)
            seq = seq[:300]
            yield from pages(text, seq, [seq[145], seq[-2], seq[-1]])


def invalid():
    for field in ["BYSECOND=60", "BYHOUR=24", "BYMINUTE=-1", "BYSECOND=+0",
                  "BYHOUR=0,00", "BYMINUTE=000", "BYSECOND=0,", "BYMINUTE=0;BYMINUTE=0",
                  "BYHOUR=1", "BYMINUTE=1", "BYSECOND=1", "BYDAY=1TH"]:
        yield dict(ical="DTSTART:20260101T000000Z\nRRULE:FREQ=DAILY;"+field,
                   after="2026-01-01T00:00:00Z", count=1), "invalid_spec"


def generated(args):
    starts = [
        (None, datetime(2026, 1, 31, 23, 57)),
        (ZoneInfo("America/New_York"), datetime(2026, 3, 8, 1, 57)),
        (ZoneInfo("America/New_York"), datetime(2026, 11, 1, 0, 57)),
        (ZoneInfo("Australia/Lord_Howe"), datetime(2026, 10, 4, 1, 57)),
    ]
    for rng in trial_rngs(args):
        zone, start = rng.choice(starts)
        anchor = start.replace(second=rng.randrange(60))
        step = rng.choice((7, 37, 59, 61, 127, 239))
        seconds = {anchor.second, *rng.sample(range(60), rng.randint(2, 7))}
        count = rng.randint(3, 55)
        rule = f"FREQ=SECONDLY;INTERVAL={step};BYSECOND=" + ",".join(map(str, sorted(seconds)))
        # The bounded oracle steps the civil grid directly. Every step is
        # coprime to 60, so each minute-field cycle visits all second residues.
        labels = []
        for index in range(60 * (count + 2) + 3600 // step):
            label = anchor + index * step * SECOND
            if label.second in seconds and (zone is None or first(label, zone)):
                labels.append(label)
                if len(labels) == count:
                    break
        assert len(labels) == count
        yield from generated_pages(rng, zone, anchor, rule, labels)


if __name__ == "__main__":
    args = generated_args()
    if args.trials is None and args.trial is None:
        check("invalid time selectors", invalid())
        check("UTC time selectors", utc())
        check("clock boundaries", special())
        check("clock transitions", transitions())
        check("clock phase", phases())
        check("sparse final slots", sparse())
        check("irregular cycles", cycles())
    check(f"generated clock (seed {args.seed})", generated(args))
