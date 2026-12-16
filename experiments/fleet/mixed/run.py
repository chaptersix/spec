"""Linux. Run after build-mixed.sh, with an optional 'capacity' argument."""
import csv
import subprocess
import sys

unique = sys.argv[1:] == ["unique"]
capacity = unique or sys.argv[1:] == ["capacity"]
out = csv.writer(sys.stdout, lineterminator="\n")
out.writerow("trial,engine,case,count,variants,pass,setup_ns,pass_ns,checksum,peak_kib".split(","))
cases = [(case, 4096, 32) for case in "utc gap fold jitter exclude union mixed".split()]
cases.append(("mixed", 4096, 4096))
engines = ["base", "rust", "zig"]
if capacity:
    cases = [("mixed", 84_000, 84_000)] if unique else [("mixed", 44_500_000, 32)]
    engines = ["rust", "zig"]
sums = {}
for trial in range(1 if capacity else 3):
    for case, count, variants in cases:
        for engine in engines:
            args = ["build/mixed", engine, case, str(count), str(variants)]
            data = subprocess.check_output(args + (["1"] if capacity else []), text=True)
            rows = list(csv.reader(data.splitlines()))
            assert len(rows) == (1 if capacity else 6)
            for i, row in enumerate(rows):
                assert row[:5] == [engine, case, str(count), str(variants), str(i)]
                assert sums.setdefault((case, variants, i), row[7]) == row[7], row
                assert int(row[8]) <= 1024**2, row
                out.writerow([trial, *row])
            sys.stdout.flush()
    engines = engines[1:] + engines[:1]
