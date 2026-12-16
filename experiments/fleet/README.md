# Weekly UTC fleet experiment

See also the [mixed planner benchmark](mixed/README.md) for DST, jitter, exclusions, unions and planner lifecycle measurements.

How many independent weekly UTC schedules can one Linux process hold below
1 GiB of peak RSS? How long does one thread take to move every cursor to
its next fire?

## Reproduce

Run from the repository root on Linux x86-64 with Zig 0.14.1, Rust 1.98.1
and Python 3. Set ZIG to the executable path if needed. Pick an allowed CPU.

```sh
bash experiments/fleet/build.sh
taskset -c 3 python3 experiments/fleet/run.py > build/weekly-fleet.csv
```

The driver first checks three consecutive occurrences for each of the
604,800 possible weekly phases against the repository's Rust Plan. Then
it runs three fresh processes per case, reversing order for trial two.
Each process does one warm-up pass followed by five timed passes. The
runner checks every pass checksum against other runs at the same count.
It fails if the larger of Linux VmHWM and sampled smaps_rollup RSS exceeds
1,048,576 KiB. This measures the process budget after the fact. It does
not impose a cgroup limit or find the last possible slot. Reduce counts
in run.py on hosts with higher overhead.

## What fits in a slot

The fixture uses the UTC permutation from checks/fleet.py. Rules repeat
after one week of slots, each with independent storage and a starting
cursor of 2026-01-01 UTC plus the slot index modulo 17 seconds. All three
engines retain each complete JSON input padded with spaces to 56 bytes.
No plan or source interning is involved.

* General Rust stores a Plan and Unix cursor per slot. Each pass converts
  the cursor to a timestamp and asks a fresh occurrences iterator for one
  result. This models repeated seeks and includes iterator setup.
* Zig and compact Rust compile the generated cron fields into seconds
  since Sunday midnight. A separate contiguous array holds that u32 and
  an i64 Unix cursor per slot (16 bytes including alignment). Each pass
  computes the strictly following occurrence and writes it back. The
  source array stays resident outside the timed loop. Zig handles the
  entire pass in one call from the common Rust driver.

These are benchmark-only compilers for trusted fixture strings. The
16-byte state is sufficient for a single unbounded weekly UTC rule without
jitter or exclusions. There is no DST, update handling, backfill, preview
buffer, logging, persistence or dispatch. Compilation and input generation
are outside the timer. Comparing against general Rust measures the combined
effect of specialization, layout and API choice. Comparing the compact
engines isolates the language implementations more closely.

## Results on AMD Ryzen AI MAX+ 395

Median of 15 warm passes, maximum observed process memory across three
trials. See [raw measurements](../../measurements/weekly-fleet.csv).

| Engine | Slots | Peak KiB | Full pass ms |
| --- | ---: | ---: | ---: |
| General Rust | 1,650,000 | 1,046,908 | 204.153 |
| Zig | 1,650,000 | 118,672 | 2.157 |
| Compact Rust | 1,650,000 | 118,672 | 2.041 |
| Zig | 14,850,000 | 1,046,772 | 19.466 |
| Compact Rust | 14,850,000 | 1,046,784 | 18.561 |

Both compact engines held nine times as many slots at similar peak RSS.
At equal count, compact Rust took about one hundredth of the repeated
seek time. Rust took about 5% less time than Zig at the large count on
this machine. The practical candidate for integration is a Rust fast path
after normal admission, with the general evaluator retained for other
rules. A production comparison should also measure persistent iterators
and mixed workloads before extrapolating these gains.
