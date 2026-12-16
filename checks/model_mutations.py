"""Require a real invariant counterexample for each deliberate planner fault."""
from pathlib import Path
import subprocess
import tempfile

faults = {
    "discard pending jitter on patch": ('if (op=="patch") cursor', 'if (op=="patch") t'),
    "cap jitter at next accepted start": ('first(raw(v).filter', 'first(selected(v).filter'),
    "hide delayed preview": ('later(cursor,now-4)', 'later(cursor,now)'),
    "lose checkpoint": ('checkpoint else', '-1 else'),
    "commit failed advance": ('checkpoint else', 'if (op=="abort" and due<=t) due else checkpoint else'),
    "double emission": ('emitted+1', 'emitted+2'),
    "inherit backlog after replacement": ('if (replace) later(cursor,t)', 'if (replace) cursor'),
}
source = Path("models/Planner.qnt").read_text()
with tempfile.TemporaryDirectory() as directory:
    model = Path(directory) / "Planner.qnt"
    for name, (before, after) in faults.items():
        if source.count(before) != 1:
            raise SystemExit(f"stale mutation for {name}")
        model.write_text(source.replace(before, after))
        result = subprocess.run(
            ["quint", "run", str(model), "--backend=typescript", "--max-steps=20",
             "--max-samples=500", "--invariant=correct", "--seed=44", "--verbosity=1"],
            stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, timeout=60)
        if not result.returncode or "Invariant violated" not in result.stdout:
            raise SystemExit(f"missing counterexample for {name}\n{result.stdout}")
        print("Detected", name)
