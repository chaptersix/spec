#!/bin/bash
set -eu
cd "$(dirname "$0")/../.."
mkdir -p build
export CGO_ENABLED=0
go build -o build/simd-go ./experiments/simd/go
# Force the existing scan for comparison, leaving the Go source untouched.
python3 - <<'OVERLAY'
import json
from pathlib import Path
src = Path('exclusions.go').resolve()
dst = Path('build/_scan.go').resolve()
text = src.read_text()
assert text.count('if len(cals) < 8 {') == 1
dst.write_text(text.replace('if len(cals) < 8 {','if len(cals) >= 0 {'))
Path('build/scan.json').write_text(json.dumps({'Replace':{str(src):str(dst)}}))
OVERLAY
go build -overlay=build/scan.json -o build/simd-go-scan ./experiments/simd/go
"${ZIG:-zig}" build-obj experiments/simd/intersect.zig -O ReleaseFast -fPIC -mcpu=baseline+avx2 -femit-bin=build/intersect.o
python3 - <<'PY'
import json, subprocess
for meter in (False, True):
    features = 'exclusion-bench' + (',measure-alloc' if meter else '')
    result = subprocess.check_output(['cargo','build','--locked','--release','--lib',
        '--manifest-path','rust/Cargo.toml','--features',features,'--message-format=json-render-diagnostics'], text=True)
    args = ['rustc','--edition=2021','-O','experiments/simd/main.rs',
            '-C','link-arg=build/intersect.o','-L','dependency=rust/target/release/deps']
    if meter:
        args.extend(['--cfg','feature="measure-alloc"'])
    for item in map(json.loads,result.splitlines()):
        if item['reason']=='compiler-artifact' and item['target']['name'] in ('serde_json','temporal_schedule_spec'):
            args.extend(['--extern',item['target']['name']+'='+item['filenames'][0]])
    subprocess.run(args+['-o','build/simd-memory' if meter else 'build/simd'],check=True)
    if not meter:
        subprocess.run(args+['--test','-o','build/simd-tests'],check=True)
        subprocess.run(['build/simd-tests'],check=True)
PY
