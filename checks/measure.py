"""Cross-check the exact 100 outputs, then measure one native process at a time."""
import csv, json, statistics, subprocess, sys
from pathlib import Path

START = '2026-01-01T00:00:00Z'
NY = 'America/New_York'
def daily(n):
    # Distinct minute, hour, weekday combinations resist single-field merging.
    return dict(timezoneName=NY,jitter="90s",cronString=[
        f"{i%60} {i%23} * * {i%7}" for i in range(n)])

cases = {
    "weekday": (START,dict(cronString=["30 9 * * MON-FRI"],timezoneName=NY)),
    "utc": (START,dict(cronString=["0 9 * * *"])),
    "jitter": (START,dict(cronString=["30 9 * * MON-FRI"],timezoneName=NY,jitter="90s")),
    "interval": (START, dict(interval=[{"interval":"60s"}])),
    "dense": (START,dict(cronString=["* * * * * * *"],timezoneName=NY)),
    "fold": ("2026-10-25T00:00:00Z",dict(cronString=["*/5 * * * *"],timezoneName="Europe/Berlin")),
    "sparse-first": (START,dict(cronString=["0 0 0 1 1 * 2100","* * * * * * *"],timezoneName=NY)),
    "daily32": (START,daily(32)),
    "daily128": (START,daily(128)),
    "exclude64": (START,dict(cronString=["@every 1m"],excludeCalendar=[
        dict(hour=str(i//60),minute=str(i%60)) for i in range(64)])),
}

def run(exe, *args):
    return subprocess.check_output(["build/"+exe,*args],text=True,timeout=90)

def sample(exe, *args):
    return {s.split()[0]:list(map(int,s.split()[1:])) for s in run(exe,*args).splitlines()}

def main(reps):
    out=csv.writer(sys.stdout,lineterminator="\n")
    out.writerow("case,engine,operation,ns,allocated_bytes,allocations,retained_bytes".split(","))
    for name,(start,spec) in cases.items():
        path=Path("build")/(name+".json")
        path.write_text(json.dumps(spec,separators=(",",":")))
        args=(str(path),start)
        a,b=[json.loads(run(exe,*args,"check")) for exe in ("go-measure","rust-measure")]
        if len(a)!=100 or a!=b: raise ValueError(f"output mismatch in {name}")
        runs={"go":[],"rust":[]}
        for i in range(reps):
            for engine in (("go","rust") if i%2==0 else ("rust","go")):
                values=sample(engine+"-measure",*args)
                if engine=="rust":
                    memory=sample("rust-memory",*args)
                    values["retained"]=memory["retained"]
                    for k in ("compile","one","batch","numeric","stream"):
                        values[k][1:]=memory[k][1:]
                runs[engine].append(values)
        for engine,results in runs.items():
            for op in results[0]:
                vals=[int(statistics.median(c)) for c in zip(*(r[op] for r in results))]
                out.writerow([name,engine,op]+(["","","",*vals] if op=="retained" else [*vals,""]))
        sys.stdout.flush()
if __name__=="__main__":
    main(int(sys.argv[1]) if len(sys.argv)>1 else 5)
