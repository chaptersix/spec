#!/bin/bash
set -eu
cd "$(dirname "$0")/../.."
mkdir -p build
"${ZIG:-zig}" build-obj experiments/fleet/lifecycle.zig -O ReleaseFast -fPIC -mcpu=baseline -femit-bin=build/lifecycle.o
cargo build --locked --release --manifest-path rust/Cargo.toml --lib --message-format=json > build/fleet-build.jsonl
python3 - <<'PY'
import json, subprocess
args = ['rustc','--edition=2021','-O','experiments/fleet/mixed/main.rs','-o','build/mixed',
        '-C','link-arg=build/lifecycle.o','-L','dependency=rust/target/release/deps']
for item in map(json.loads, open('build/fleet-build.jsonl')):
    if item['reason']=='compiler-artifact' and item['target']['name'] in ('serde_json','chrono','temporal_schedule_spec'):
        args.extend(['--extern',item['target']['name']+'='+item['filenames'][0]])
subprocess.run(args, check=True)
PY
