"""Independent checks for COUNT boundaries, ordinal weekdays and civil strides."""
from datetime import datetime, timedelta
from pathlib import Path
import random
from zoneinfo import ZoneInfo

from dateutil.rrule import rrulestr

from recurrence import UTC, DAY, basic, stamp, check, first


def pages(text, seq, cursors, size=5):
    for cursor in cursors:
        want = [stamp(t) for t in seq if t > cursor][:size]
        yield dict(ical=text, after=stamp(cursor), count=size), want or "no_match"


def ordinals():
    for rule in [
        "MONTHLY;BYDAY=1MO,-1FR", "MONTHLY;BYDAY=+2TU,-2TU;BYSETPOS=-1",
        "MONTHLY;BYDAY=5TH", "MONTHLY;BYDAY=-1WE;BYMONTHDAY=-1,-2,-3",
        "YEARLY;BYDAY=1MO,-1FR", "YEARLY;BYDAY=53SU",
        "YEARLY;BYMONTH=2,5,12;BYDAY=-1MO,1TU",
        "YEARLY;BYDAY=TH;BYMONTHDAY=1",
    ]:
        for interval in (1, 2, 5):
            # Select a synchronized anchor, including rare 53rd weekdays.
            start = rrulestr("FREQ=" + rule, dtstart=datetime(2001, 1, 1, tzinfo=UTC))[0]
            for end in ("COUNT=19", "UNTIL=21001231T235959Z"):
                text = f"DTSTART:{basic(start)}Z\nRRULE:FREQ={rule};INTERVAL={interval};{end}"
                seq = [t for t in rrulestr(text) if t.year <= 2100]
                yield from pages(text, seq, [start - DAY, start, seq[-1] - DAY, seq[-1]])
    # A plain and numbered weekday form a union. Resolve overlaps only once.
    text = "DTSTART:20260101T090000Z\nRRULE:FREQ=MONTHLY;BYDAY=TH,1TH,-1FR;COUNT=7"
    seq = [datetime(2026, m, d, 9, tzinfo=UTC) for m, d in
           [(1, 1), (1, 8), (1, 15), (1, 22), (1, 29), (1, 30), (2, 5)]]
    yield from pages(text, seq, [seq[0] - DAY, seq[-2], seq[-1]], 10)


def strides():
    transitions = {tuple(row.split()[:2]) for row in Path("transition_cases.txt").read_text().splitlines()}
    transitions.add(("Pacific/Apia", str(int(datetime(2011, 12, 30, 10, tzinfo=UTC).timestamp()))))
    for name, second in sorted(transitions):
        zone = ZoneInfo(name)
        at = datetime.fromtimestamp(int(second), UTC)
        for frequency, step, interval in [("MINUTELY", 60, 17), ("HOURLY", 3600, 1)]:
            start = (at - timedelta(hours=4)).astimezone(zone).replace(tzinfo=None)
            text = f"DTSTART;TZID={name}:{basic(start)}\nRRULE:FREQ={frequency};INTERVAL={interval};COUNT=24"
            seq = []
            label = start
            while len(seq) < 24:
                if (t := first(label, zone)) is not None:
                    seq.append(t)
                label += timedelta(seconds=step*interval)
            yield from pages(text, seq, [at - timedelta(seconds=1), at, seq[-2], seq[-1]])
    for freq in ("HOURLY", "MINUTELY", "SECONDLY"):
        for interval in (1, 7, 9999):
            text = (f"DTSTART:20000228T235959Z\nRRULE:FREQ={freq};INTERVAL={interval};COUNT=30"
                    "\nEXDATE:20000228T235959Z\nRDATE:20500101T120000Z")
            seq = list(rrulestr(text))
            yield from pages(text, seq, [seq[0]-DAY, seq[4], seq[-3], seq[-2], seq[-1]])
    # A second-wise scan of a repeated hour or a skipped date is avoidable.
    for start, cursor, want in [
        ("America/New_York:20261101T015958", "2026-11-01T06:15:00Z", "2026-11-01T07:00:00Z"),
        ("America/New_York:20260308T015958", "2026-03-08T06:59:59Z", "2026-03-08T07:00:00Z"),
        ("Pacific/Apia:20111229T235958", "2011-12-30T09:59:59Z", "2011-12-30T10:00:00Z"),
    ]:
        text = f"DTSTART;TZID={start}\nRRULE:FREQ=SECONDLY;COUNT=3"
        yield dict(ical=text, after=cursor, count=5), [want]
        yield dict(ical=text, after=want, count=5), "no_match"
    for rule, cursor, want in [
        ("SECONDLY", "2099-01-01T00:00:00.5Z", ["2099-01-01T00:00:01Z"]),
        ("SECONDLY;COUNT=1000000", "2000-01-12T13:46:38Z", ["2000-01-12T13:46:39Z"]),
        ("SECONDLY;COUNT=1000000", "2099-01-01T00:00:00Z", "no_match"),
        ("MINUTELY;UNTIL=20000101T000100Z", "2000-01-01T00:00:00Z", ["2000-01-01T00:01:00Z"]),
        ("HOURLY;INTERVAL=9999", "2100-12-31T23:59:59Z", "no_match"),
    ]:
        yield dict(ical=f"DTSTART:20000101T000000Z\nRRULE:FREQ={rule}", after=cursor, count=1), want


def boundaries():
    # Generate naive local dates first. Only real wall labels spend COUNT.
    zone = ZoneInfo("America/New_York")
    anchor = datetime(2026, 1, 1, 2, 30)
    for rule in ["DAILY", "WEEKLY;BYDAY=MO,TH,SU", "WEEKLY;INTERVAL=3;WKST=FR;BYDAY=TH,SU",
                 "MONTHLY;BYMONTHDAY=1,10,20,-1", "MONTHLY;BYDAY=1TH,-1MO",
                 "YEARLY;BYMONTH=1,3,5,7,11;BYMONTHDAY=1,10,20,-1"]:
        labels = rrulestr("FREQ="+rule+";UNTIL=20990201T000000", dtstart=anchor)
        seq = [t for w in labels if (t := first(w, zone)) is not None]
        for n in [2, 31, 256, len(seq)-2]:
            if n >= len(seq):
                continue
            tail = seq[n-1].astimezone(zone)
            extra = seq[n+1].astimezone(zone)
            text = f"DTSTART;TZID={zone}:{basic(anchor)}\nRRULE:FREQ={rule};COUNT={n}"
            cursors = [seq[n-2], seq[n-1], seq[n]]
            yield from pages(text, seq[:n], cursors)
            text += f"\nEXDATE;TZID={zone}:{basic(tail)}\nRDATE;TZID={zone}:{basic(extra)}"
            yield from pages(text, seq[:n-1]+[extra], cursors)


def weekly():
    rng = random.Random(3323)
    weekdays = ["MO", "TU", "WE", "TH", "FR", "SA", "SU"]
    for _ in range(250):
        zone = ZoneInfo(rng.choice(["Pacific/Apia", "America/New_York", "Australia/Lord_Howe",
                                    "America/St_Johns", "Europe/Dublin", "Asia/Kathmandu"]))
        anchor = datetime(2000, 1, 1, rng.randrange(4), 15) + DAY*rng.randrange(9000)
        if not first(anchor, zone):
            continue
        days = set(rng.sample(weekdays, rng.randint(0, 6))) | {weekdays[anchor.weekday()]}
        rule = (f"WEEKLY;BYDAY={','.join(sorted(days))};WKST={rng.choice(weekdays)}"
                f";INTERVAL={rng.randint(1, 12)}")
        n = rng.randint(1, 450)
        seq = []
        for label in rrulestr("FREQ="+rule, dtstart=anchor):
            if label.year > 2100:
                break
            if (t := first(label, zone)) is not None:
                seq.append(t)
            if len(seq) == n:
                break
        text = f"DTSTART;TZID={zone}:{basic(anchor)}\nRRULE:FREQ={rule};COUNT={n}"
        yield from pages(text, seq, [seq[0]-DAY, seq[-1]-timedelta(seconds=1), seq[-1], rng.choice(seq)])


def invalid():
    for rule in ["WEEKLY;BYDAY=1TH", "MONTHLY;BYDAY=0TH", "YEARLY;BYDAY=54TH",
                 "MONTHLY;BYDAY=1TH,+01TH", "MONTHLY;BYDAY=2TH", "YEARLY;BYDAY=001TH",
                 "HOURLY;BYDAY=TH", "MINUTELY;BYMINUTE=60", "SECONDLY;INTERVAL=0"]:
        yield dict(ical="DTSTART:20260101T000000Z\nRRULE:FREQ="+rule,
                   after="2026-01-01T00:00:00Z", count=1), "invalid_spec"


if __name__ == "__main__":
    check("invalid selectors", invalid())
    check("ordinal weekdays", ordinals())
    check("COUNT boundaries", boundaries())
    check("civil strides", strides())
    check("weekly calendar ranks", weekly())
