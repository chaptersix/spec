"""Print the median measurements for each configuration and check trial coverage."""
import csv
import statistics
import sys
from collections import defaultdict

samples = defaultdict(lambda: defaultdict(list))
for row in csv.DictReader(sys.stdin):
    samples[row["case"]][row["mode"]].append(row)
modes = ("go-scan", "go", "scan", "scalar", "padded", "avx2", "zig", "vector")
for metric in ("seek_ns", "compile_ns", "live_bytes", "seek_bytes"):
    print(metric, *modes)
    for case, groups in samples.items():
        values = []
        for mode in modes:
            trials = groups[mode]
            assert sorted(int(r["trial"]) for r in trials) == list(range(5))
            values.append(round(statistics.median(float(r[metric]) for r in trials), 1))
        print(case, *values)
