"""Reject calendar search faults even when a result is otherwise plausible."""
from pathlib import Path
import subprocess
import tempfile

faults = {
    "duplicate cursor": ("lo else c+1", "lo else c"),
    "admit removed gap time": ("c,0,3,0", "c,0,4,0"),
    "skip first tick after rollback": ("c,8,end,0", "c,9,end,0"),
    "apply UTC exclusion to interval": ("xs.contains((t+off)%4)", "xs.contains(t%4)"),
    "prefer interval even when later": (
        "earlier(interval,earlier(before,earlier(shifted,after)))",
        "if (interval<end) interval else earlier(before,earlier(shifted,after))"),
}
source = Path("models/Search.qnt").read_text()
with tempfile.TemporaryDirectory() as directory:
    model = Path(directory) / "Search.qnt"
    for name, (before, after) in faults.items():
        if source.count(before) != 1:
            raise SystemExit(f"stale mutation for {name}")
        model.write_text(source.replace(before, after))
        result = subprocess.run(
            ["quint", "run", str(model), "--backend=typescript", "--max-steps=13",
             "--max-samples=500", "--invariant=correct", "--seed=45", "--verbosity=1"],
            stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, timeout=60)
        if not result.returncode or "Invariant violated" not in result.stdout:
            raise SystemExit(f"missing counterexample for {name}\n{result.stdout}")
        print("Detected", name)
