"""Read raw CSV on stdin and print the medians and fixed-cursor speedups."""
import csv
import statistics
import sys
from collections import defaultdict

samples = defaultdict(lambda: defaultdict(list))
for row in csv.DictReader(sys.stdin):
    samples[row["case"]][row["mode"]].append(row)
modes = ("stock", "control", "avx2", "avx512")
for metric in ("seek_ns", "rotate_ns", "compile_ns", "live_bytes"):
    print(metric, *modes)
    for case, groups in samples.items():
        values = []
        for mode in modes:
            trials = groups[mode]
            assert sorted(int(r["trial"]) for r in trials) == list(range(5)), case
            values.append(statistics.median(float(r[metric]) for r in trials))
        gains = [round(values[0]/v, 2) for v in values[2:]] if metric == "seek_ns" else []
        print(case, *(round(v,1) for v in values), *gains)
