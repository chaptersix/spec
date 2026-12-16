"""Run from the repository root. No server, credentials or network required."""
import base64
import json
import os
from datetime import datetime, timezone
from pathlib import Path
import random
import subprocess
import sys

GO = "build/schedule"
RUST = "rust/target/release/temporal-schedule-spec"
START = "2026-01-01T00:00:00Z"
def stamp(t):
    return datetime.fromtimestamp(t,timezone.utc).isoformat().replace("+00:00","Z")

def request(spec,after=START,count=5,seed="verification"):
    return dict(spec=spec,after=after,count=count,seed=seed)

def batch(exe, data, *flags):
    result=subprocess.run([exe, *flags],input=data,stdout=subprocess.PIPE,check=True,timeout=90)
    return [json.loads(line) for line in result.stdout.splitlines()]

def compare(cases):
    data=b"".join(json.dumps(r).encode()+b"\n" for r,_ in cases)
    go,rust=batch(GO,data),batch(RUST,data)
    assert len(go)==len(rust)==len(cases)
    for (req,expected),a,b in zip(cases,go,rust):
        msg=(str(req)[:500],str(a)[:400],str(b)[:400])
        if expected in ("invalid_spec","no_match","search_limit"):
            assert isinstance(a,dict) and isinstance(b,dict) and a["code"]==b["code"]==expected,msg
        else:
            assert isinstance(a,list) and a and a==b,msg
            if expected:
                assert a[0]["Nominal"]==expected,msg
    return len(cases)

def year_exclusions():
    every = dict(second="*", minute="*", hour="*")
    for zone, first in [("UTC", "2100-01-01T00:00:00Z"),
                        ("America/New_York", "2100-01-01T05:00:00Z"),
                        ("Asia/Kathmandu", "2099-12-31T18:15:00Z")]:
        spec = dict(timezoneName=zone, calendar=[every],
                    excludeCalendar=[dict(every, year="2000-2099")])
        yield request(spec, count=2), first
    spec = dict(calendar=[every], excludeCalendar=[dict(every, year="2000-2100")])
    yield request(spec, count=1), "no_match"
    yield request(spec, "1999-12-31T23:59:58Z", 1), "1999-12-31T23:59:59Z"
    yield request(dict(spec, calendar=[dict(every, year="2024-2096/4")])), "no_match"
    # Sparse exclusions must leave the first unselected year visible.
    yield request(dict(spec, excludeCalendar=[dict(every, year="2026-2100/2")])), "2027-01-01T00:00:00Z"


def corpus():
    yield from year_exclusions()
    for duration, expected in [("5s/", "00:00:05"), ("1000000μs", "00:00:01"),
                               ("+5s", "00:00:05"), ("1.0000000001h", "01:00:00"),
                               ("5s/0", "00:00:05"), ("5s/+2s", "00:00:02")]:
        yield request(dict(cronString=["@every " + duration])), "2026-01-01T" + expected + "Z"
    yield request(dict(cronString=["@daily"]), "0001-01-01T00:00:00Z"), "1970-01-01T00:00:00Z"
    yield request(dict(cronString=None, interval=[dict(interval="10s")])), "2026-01-01T00:00:10Z"
    yield request(dict(timezoneName=None, calendar=[dict(hour=None)])), "2026-01-02T00:00:00Z"
    yield request(dict(cronString=[None])), "invalid_spec"
    for line in Path("checks/requests.jsonl").read_text().splitlines():
        yield json.loads(line),None
    for s in [{},{"structuredCalendar":[{}]},{"calendar":[{"month":"FEB","dayOfMonth":"31"}]},
              {"cronString":["0 0 29 feb * 2100"]},{"cronString":["@daily","bad"]},
              {"interval":[{"interval":"0.5s"}]},{"interval":[{"interval":"3s","phase":"3s"}]},
              {"cronString":["@hourly"],"jitter":"-1s"},
              {"cronString":["@daily"],"timezoneName":"Invalid/Zone"},
              {"cronString":["@daily"],"excludeStructuredCalendar":[{"hour":[{"start":24}]}]},
              {"cronString":["@daily"],"startTime":START,"endTime":"2025-01-01T00:00:00Z"},
              {"cronString":["*/4294967296 * * * *"]}]:
        yield request(s),"invalid_spec"
    yield request({"cronString":["0 0 * * * 2025"]}),"no_match"
    yield request({"cronString":["0 0 29 feb *"]}),"2028-02-29T00:00:00Z"
    yield request({"interval":[{"interval":"2522880000s","phase":"1892160000s"}]}),"2029-12-17T00:00:00Z"
    yield request({"interval":[{"interval":"1s"}],"startTime":"2026-01-02T00:00:00.001Z"}),"2026-01-02T00:00:01Z"
    yield request({"interval":[{"interval":"1s"}],"startTime":"2026-01-02T00:00:00.001Z","endTime":"2026-01-02T00:00:00.999Z"}),"no_match"
    yield request({"interval":[{"interval":"1s"}],"excludeCalendar":[{"second":"*","minute":"*","hour":"*"}]}),"no_match"
    yield request({"cronString":["@daily"],"excludeCalendar":[{}]}),"no_match"
    yield request({"cronString":["@daily","0 12 * * *"],"excludeCalendar":[{}]}),"2026-01-01T12:00:00Z"
    structured={k:[{"start":lo,"end":hi}] for k,lo,hi in [
        ("second",0,59),("minute",0,59),("hour",0,23),("dayOfWeek",0,6),("dayOfMonth",1,31),("month",1,12)]}
    yield request({"structuredCalendar":[structured],"excludeStructuredCalendar":[dict(structured,second=[{"start":1,"end":55}])]}),None
    path=Path(os.getenv("ZONEINFO","/usr/share/zoneinfo"))/"Europe/Berlin"
    if path.is_file():
        yield request({"calendar":[{"hour":"2","minute":"30"}],"timezoneData":base64.b64encode(path.read_bytes()).decode()},"2026-10-25T00:00:00Z"),"2026-10-25T00:30:00Z"
    # Exercise cached heads, ties, excluded lookahead and jitter on both
    # sides of a fold. Reverse the sources to expose order-dependent pruning.
    rules = ["0 0 0 1 1 * 2100", "*/5 * * * *", "*/10 2 * * *"]
    for order in (rules, rules[::-1]):
        yield request({"cronString": order, "timezoneName": "Europe/Berlin",
                       "excludeCalendar": [{"hour": "2", "minute": "15"}],
                       "jitter": "800s"}, "2026-10-25T00:00:00Z", 40), "2026-10-25T00:05:00Z"
    rng=random.Random(723)
    for i in range(500):
        zone=rng.choice(["UTC","America/New_York","Europe/Berlin","Asia/Kathmandu","Australia/Lord_Howe"])
        rule=f"{rng.randrange(60)} {rng.randrange(24)} * * MON-FRI"
        s={"cronString":[rule,rule,"*/15 * * * *"],"timezoneName":zone,
           "jitter":f"{rng.randrange(9999)}.123s","excludeCalendar":[{"minute":"15","hour":"*"}]}
        if i%2:
            s["interval"]=[{"interval":f"{rng.randrange(2,420)}.8s","phase":"1.25s"}]
        yield request(s,stamp(rng.randrange(1600000000,1880000000)),12,"x"*(i%190)),None

def portable_zones():
    ny = "America/New_York"
    invalid = [dict(timezoneName=name, cronString=["@daily"]) for name in
               ["Local", "posixrules", "right/UTC", "posix/UTC", "America//New_York"]]
    invalid.extend([
        dict(cronString=["TZ=Invalid/Zone @every 5s"]),
        dict(cronString=["TZ= @every 5s"]),
        dict(cronString=[f"TZ={ny} @every 5s"], timezoneName="Europe/Berlin"),
    ])
    mixed = dict(cronString=[f"TZ={ny} 0 0 * * *", f"CRON_TZ={ny} @every 5s"])
    # Exclude local midnight. Epoch ticks still fire at multiples of five.
    local = dict(cronString=[f"TZ={ny} @every 5s"], excludeCalendar=[dict(second="5")])
    requests = [request(s, count=1) for s in [*invalid, mixed]]
    requests.append(request(local, "2026-01-01T05:00:00Z", 1))
    data = "".join(json.dumps(q) + "\n" for q in requests).encode()
    for driver in (GO, RUST):
        rows = batch(driver, data, "--portable")
        assert len(rows) == len(requests)
        assert all(r["code"] == "invalid_spec" for r in rows[:-2]), rows
        assert rows[-2][0]["Next"] == "2026-01-01T00:00:05Z", rows
        assert rows[-1][0]["Next"] == "2026-01-01T05:00:10Z", rows
        legacy = batch(driver, data)
        assert legacy[5][0]["Next"] == "2026-01-01T00:00:05Z"
        assert legacy[-2]["code"] == "invalid_spec"
        assert legacy[-1][0]["Next"] == "2026-01-01T05:00:05Z"
    for cmd in (["build/verify"], [RUST, "verify"]):
        raw = (json.dumps(mixed) + "\n").encode()
        assert subprocess.check_output([*cmd, "--portable"], input=raw, timeout=5) == raw
        assert subprocess.run([*cmd, "extra"], input=raw, capture_output=True, timeout=5).returncode


def transitions():
    for line in Path("transition_cases.txt").read_text().splitlines():
        zone,_,h,m,cursor,want=line.split()
        yield request({"timezoneName":zone,"calendar":[{"hour":h,"minute":m}]},stamp(int(cursor)),1),stamp(int(want))

def roundtrip():
    raw=b' \n{ "cron_string" : ["@daily # keep","@daily # keep"], "timezoneName":"UTC" }\n'
    for cmd in [["build/verify"],[RUST,"verify"]]:
        assert subprocess.check_output(cmd,input=raw)==raw
        p=subprocess.run(cmd,input=b'{"cronString":["0 0 31 feb *"]}',capture_output=True)
        assert p.returncode==1 and not p.stdout and json.loads(p.stderr)["code"]=="invalid_spec"

if __name__=="__main__":
    roundtrip()
    portable_zones()
    print("contract cases",compare(list(corpus())))
    if "--transitions" in sys.argv:
        print("transition cases",compare(list(transitions())))
