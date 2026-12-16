"""Project Quint 0.35.0 model-based testing ITF traces to a stable Go fixture."""
import argparse
import json
from pathlib import Path
import subprocess
import tempfile

FIXTURE = Path("testdata/planner.json")
TRACES = 64
STEPS = 12


def number(field):
    return int(field["#bigint"])


def read_trace(path):
    states = json.loads(path.read_text())["states"]
    if len(states) != STEPS + 1:
        raise ValueError(f"truncated Quint trace {path}")
    trace = []
    for state in states:
        op = state["mbt::actionTaken"]
        if op == "step":
            op = state["mbt::nondetPicks"]["op"]["value"]
        row = {"op": op}
        for field in ("now", "revision", "checkpoint", "accepted", "last"):
            row[field] = number(state[field])
        row["pending"] = sorted(map(number, state["pending"]["#set"]))
        trace.append(row)
    return trace


def generate():
    with tempfile.TemporaryDirectory() as directory:
        destination = Path(directory)
        subprocess.run([
            "quint", "run", "models/Planner.qnt", "--backend=typescript", "--mbt",
            "--invariant=correct", "--seed=44", "--verbosity=1",
            f"--max-samples={TRACES}", f"--n-traces={TRACES}", f"--max-steps={STEPS}",
            "--out-itf=" + str(destination / "trace{seq}.json"),
        ], check=True, timeout=60)
        # Keep whole traces that exercise a new fire or operation outcome.
        seen = set()
        traces = []
        for i in range(TRACES):
            trace = read_trace(destination / f"trace{i}.json")
            coverage = {("fire", row["last"]) for row in trace}
            coverage.update((b["op"], b["revision"], bool(b["pending"]),
                             b["accepted"] > a["accepted"])
                            for a, b in zip(trace, trace[1:]))
            if coverage - seen:
                traces.append(trace)
                seen.update(coverage)
    # Keep one state per line and omit ITF timestamps, paths and backend metadata.
    return "[\n" + ",\n".join(
        "  [\n" + ",\n".join("    " + json.dumps(row, separators=(",", ":"))
                              for row in trace) + "\n  ]"
        for trace in traces
    ) + "\n]\n"


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true")
    args = parser.parse_args()
    fixture = generate()
    if args.check:
        if FIXTURE.read_text() != fixture:
            raise SystemExit("stale planner traces, regenerate with python3 checks/trace_planner.py")
    else:
        FIXTURE.parent.mkdir(exist_ok=True)
        FIXTURE.write_text(fixture)
