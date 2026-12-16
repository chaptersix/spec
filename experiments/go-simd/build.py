"""Generate Go build overlays without editing the default evaluator."""
import json
import os
from pathlib import Path
import subprocess

root = Path(__file__).resolve().parents[2]
os.chdir(root)
out = root / "build"
out.mkdir(exist_ok=True)
source = Path(__file__).with_name("exclusions.go.tmpl").read_text()
for mode, lanes in [("stock", 0), ("control", 0), ("avx2", 4), ("avx512", 8)]:
    flags = []
    env = dict(os.environ, CGO_ENABLED="0", GOAMD64="v1", GOEXPERIMENT="" if mode == "stock" else "simd")
    if lanes:
        zero = "mask.IsZero()" if lanes == 4 else "mask.NotEqual(archsimd.Uint64x8{}).ToBits()==0"
        code = source.replace("WIDTH", str(lanes)).replace("FEATURE", mode.upper()).replace("ZERO", zero)
        impl = out / f"_{mode}.go"
        impl.write_text(code)
        subprocess.run(["gofmt", "-w", impl], check=True)
        # The upstream test hardcodes the block count for 137 exclusions.
        test = root / "exclusions_test.go"
        adjusted = out / f"_{mode}_test.go"
        assert test.read_text().count("len(cs.blocks) != 3") == 1
        adjusted.write_text(test.read_text().replace("len(cs.blocks) != 3", "len(cs.blocks) != 1"))
        overlay = out / f"{mode}.json"
        overlay.write_text(json.dumps({"Replace": {
            str(root / "exclusions.go"): str(impl), str(test): str(adjusted)}}))
        flags = ["-overlay", str(overlay)]
    subprocess.run(["go", "build", *flags, "-o", out / ("seek-" + mode),
                    "./experiments/go-simd"], check=True, env=env)
    if lanes:
        subprocess.run(["go", "test", *flags, "."], check=True, env=env)
