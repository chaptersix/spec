"""Inject one fault at a time using Go overlays. Never edit the checkout."""
import json, pathlib, subprocess, tempfile

mutants = [
    ("spec.go", "q--", "q++", "TestIntervalLatticeOracle"),
    ("spec.go", "heads[i] > ts", "heads[i] >= ts", "TestIterator"),
    ("calendar.go", "end.Add(-time.Second)", "end", "TestSecondEnumeration"),
    ("planner.go", "after := p.cursor", "after := now", "TestPendingAcrossUpdate"),
    ("spec.go", "if maxJitter < time.Millisecond", "if true", "TestHistoricalInputs"),
]
with tempfile.TemporaryDirectory() as temp:
    overlay = pathlib.Path(temp)/"overlay.json"
    for name, old, new, test in mutants:
        path = pathlib.Path(name).resolve()
        source = path.read_text()
        assert source.count(old) == 1, old
        replacement = pathlib.Path(temp)/name
        replacement.write_text(source.replace(old, new))
        overlay.write_text(json.dumps({"Replace": {str(path): str(replacement)}}))
        run = subprocess.run(["go", "test", "-count=1", "-overlay", str(overlay),
                              "-run", "^"+test+"$", "."], capture_output=True, text=True, timeout=60)
        if run.returncode != 1 or "--- FAIL: "+test not in run.stdout:
            raise RuntimeError(f"mutation survived or test did not run: {old}\n{run.stdout}\n{run.stderr}")
        print(test, "caught", old, "->", new)
