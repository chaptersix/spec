"""Run from the repository root. Pin the parent with taskset for affinity."""
import csv
import statistics
import subprocess
import sys

common = 1_650_000
large = 14_850_000
cases = [("general", common), ("zig", common), ("rust", common),
         ("zig", large), ("rust", large)]
subprocess.run(["build/weekly", "check", "0"], check=True)
out = csv.writer(sys.stdout, lineterminator="\n")
out.writerow("trial,engine,count,pass,ns,checksum,peak_kib".split(","))
sums = {}
for trial in range(3):
    for engine, count in (cases if trial % 2 == 0 else reversed(cases)):
        data = subprocess.check_output(["build/weekly", engine, str(count)], text=True)
        rows = list(csv.reader(data.splitlines()))
        assert len(rows) == 6
        for i, row in enumerate(rows):
            assert row[:3] == [engine, str(count), str(i)]
            assert sums.setdefault((count, i), row[4]) == row[4]
            assert int(row[5]) <= 1024**2, row
            out.writerow([trial, *row])
        sys.stdout.flush()
        print(engine, count, statistics.median(int(r[3]) for r in rows[1:]),
              max(int(r[5]) for r in rows), file=sys.stderr)
