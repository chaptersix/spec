#!/bin/bash
set -eu
cd "$(dirname "$0")/../.."
mkdir -p build
"${ZIG:-zig}" build-obj experiments/fleet/weekly.zig -O ReleaseFast -fPIC -mcpu=baseline -femit-bin=build/weekly.o
cargo build --locked --release --manifest-path rust/Cargo.toml --lib --message-format=json > build/fleet-build.jsonl
python3 - <<'PY'
import json, subprocess
args = ['rustc','--edition=2021','-O','experiments/fleet/main.rs','-o','build/weekly',
        '-C','link-arg=build/weekly.o','-L','dependency=rust/target/release/deps']
for item in map(json.loads, open('build/fleet-build.jsonl')):
    if item['reason']=='compiler-artifact' and item['target']['name'] in ('chrono','temporal_schedule_spec'):
        args.extend(['--extern',item['target']['name']+'='+item['filenames'][0]])
subprocess.run(args, check=True)
PY
