"""Summarize the replicated Go benchmarks, preserving sample ranges."""
import csv
import statistics
import sys
from collections import defaultdict

groups = defaultdict(list)
for line in sys.stdin:
    fields = line.split()
    if fields and fields[0].startswith("BenchmarkUnionExperiment/"):
        groups[fields[0]].append((float(fields[2]), int(fields[4]), int(fields[6])))
if not groups:
    raise SystemExit("no benchmarks found")
out = csv.writer(sys.stdout, lineterminator="\n")
out.writerow(["benchmark", "median_ns", "min_ns", "max_ns", "bytes", "allocations"])
for key, rows in groups.items():
    if len(rows) != 3:
        raise SystemExit(f"expected three measurements for {key}")
    ns, size, alloc = zip(*rows)
    out.writerow([key, statistics.median(ns), min(ns), max(ns),
                  statistics.median(size), statistics.median(alloc)])
