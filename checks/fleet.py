"""Generate unique weekly wall times and measure independent Linux processes."""
import csv
import json
from pathlib import Path
import subprocess
import sys
import tempfile

def workload(zone, count):
    for i in range(count):
        # A permutation of seconds of the week, spread across all seven days.
        day, rem = divmod((i * 7919) % 604800, 86400)
        hour, rem = divmod(rem, 3600)
        minute, second = divmod(rem, 60)
        rule = f"{second} {minute} {hour} * * {day} *"
        yield json.dumps(dict(cronString=[rule], timezoneName=zone)) + "\n"

def run(engine, path):
    with path.open() as source:
        output = subprocess.check_output(["build/"+engine+"-fleet"], stdin=source,
                                         text=True, timeout=180)
    passes, snapshots = {}, {}
    for row in csv.reader(output.splitlines()):
        if row[0] == "pass":
            passes[row[1]] = row[2:]
        else:
            snapshots[row[0]] = row[1:]
    return passes, snapshots

def main(count):
    if not 1 <= count <= 604800:
        raise ValueError("one unique second of the week required per input")
    out = csv.writer(sys.stdout, lineterminator="\n")
    out.writerow("zone,count,engine,stage,rss_kib,live_bytes,span_slack_bytes,total_gc,total_pause_ns,pass_ns,checksum,pass_gc,pass_pause_ns".split(","))
    for zone in ["UTC", "America/New_York"]:
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp)/"specs.jsonl"
            with path.open("w") as file:
                file.writelines(workload(zone, count))
            sums = set()
            for engine in ["go","rust"]:
                passes, snapshots = run(engine, path)
                for phase in ["empty","inputs","cold","warm","half","refill"]:
                    timing = passes.get(phase, [""]*4)
                    if phase in ("cold","warm","refill"):
                        sums.add(passes[phase][1])
                    out.writerow([zone,count,engine,phase,*snapshots[phase],*timing])
            if len(sums) != 1:
                raise ValueError("inconsistent fleet next-time checksums")
            sys.stdout.flush()

if __name__ == "__main__":
    main(int(sys.argv[1]) if len(sys.argv)>1 else 100000)
