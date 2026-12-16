"""Summarize the latency runs, excluding each process's first pass."""
import csv
import statistics
import sys
from collections import defaultdict

cases = defaultdict(lambda: defaultdict(list))
for row in csv.DictReader(sys.stdin):
    if row["pass"] != "0":
        cases[row["case"], row["variants"]][row["engine"]].append(int(row["pass_ns"]))
for (case, variants), engines in cases.items():
    base, rust, zig = (statistics.median(engines[k]) / 1e6 for k in ["base", "rust", "zig"])
    print(f"| {case} | {variants} | {base:.3f} | {rust:.3f} | {zig:.3f} | {base / rust:.2f}× |")
