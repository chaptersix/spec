.PHONY: test wasm serve oracle bench
test:
	go test ./...
wasm:
	GOOS=js GOARCH=wasm go build -buildvcs=false -trimpath -o web/preview.wasm ./cmd/preview
	cp "$$(go env GOROOT)/lib/wasm/wasm_exec.js" web/
serve: wasm
	python3 -m http.server 8080 --bind 127.0.0.1 --directory web
oracle:
	python3 generate.py 2026 > transition_cases.txt
	go test -tags oracle -run 'Test(TransitionOracle|LordHowePartialGap|IntervalLatticeOracle)' -v
bench:
	go test -tags oracle -run '^$$' -bench 'Benchmark(TransitionSparse|CalendarUnion|Traversal)' -benchmem

.PHONY: models
models:
	quint test models/Fold.qnt --backend=typescript
	quint test models/Gap.qnt --backend=typescript
	quint test models/CountSeek.qnt --backend=typescript
	quint test models/Clock.qnt --backend=typescript
	quint test models/Calendar.qnt --backend=typescript
	quint run models/Calendar.qnt --backend=typescript --max-samples=200 --max-steps=9 --invariant=correct --seed=42 --verbosity=1
	quint run models/Generator.qnt --backend=typescript --max-samples=500 --max-steps=40 --invariant=correct --seed=43 --verbosity=1
	quint test models/Planner.qnt --backend=typescript
	quint run models/Planner.qnt --backend=typescript --max-samples=500 --max-steps=20 --invariant=correct --seed=44 --verbosity=1
	python3 checks/model_mutations.py
	python3 checks/trace_planner.py --check
	quint run models/Resume.qnt --backend=typescript --max-samples=500 --max-steps=40 --invariant=correct --seed=46 --verbosity=1
	quint test models/Search.qnt --backend=typescript
	quint run models/Search.qnt --backend=typescript --max-samples=500 --max-steps=13 --invariant=correct --seed=45 --verbosity=1
	python3 checks/search_mutants.py

.PHONY: clients
clients:
	mkdir -p build
	CGO_ENABLED=0 go build -trimpath -o build/schedule ./cmd/schedule
	GOOS=wasip1 GOARCH=wasm go build -trimpath -o build/schedule.wasm ./cmd/schedule

.PHONY: client-test
client-test: clients wasm
	node web/smoke.cjs
	build/schedule < checks/requests.jsonl > build/native.txt
	node checks/wasi.cjs < checks/requests.jsonl > build/wasi.txt
	diff -u build/native.txt build/wasi.txt
	diff -u checks/expected.jsonl build/native.txt

.PHONY: java-oracle
java-oracle: oracle
	java checks/Offsets.java

.PHONY: verify mutations
verify:
	mkdir -p build/quint
	cd build/quint && quint verify ../../models/Calendar.qnt --invariant=correct --max-steps=9
	cd build/quint && quint verify ../../models/Generator.qnt --invariant=correct --max-steps=9
	cd build/quint && quint verify ../../models/Planner.qnt --invariant=correct --max-steps=7
	cd build/quint && quint verify ../../models/Search.qnt --invariant=correct --max-steps=0
	cd build/quint && quint verify ../../models/Fold.qnt --invariant=correct --max-steps=0
	cd build/quint && quint verify ../../models/Gap.qnt --invariant=correct --max-steps=0
	cd build/quint && quint verify ../../models/CountSeek.qnt --invariant=correct --max-steps=0
	cd build/quint && quint verify ../../models/Clock.qnt --invariant=correct --max-steps=0
mutations:
	python3 checks/mutations.py

.PHONY: native parity
native:
	mkdir -p build
	CGO_ENABLED=0 go build -o build/schedule ./cmd/schedule
	CGO_ENABLED=0 go build -o build/verify ./cmd/verify
	cargo build --locked --release --manifest-path rust/Cargo.toml
parity: native
	python3 checks/parity.py

.PHONY: native-check parity-transitions
native-check: parity
	python3 -B checks/adversarial.py
	go test -tags workcounts -run ^TestSearchWork -v .
	go test -race ./...
	go vet ./...
	cargo test --locked --manifest-path rust/Cargo.toml
parity-transitions: native
	python3 generate.py 2026 > transition_cases.txt
	python3 checks/parity.py --transitions

.PHONY: measure-build measure
measure-build:
	mkdir -p build
	CGO_ENABLED=0 go build -o build/go-measure ./cmd/measure
	cd rust && cargo build --release --locked --example measure && cp target/release/examples/measure ../build/rust-measure
	cd rust && cargo build --release --locked --features measure-alloc --example measure && cp target/release/examples/measure ../build/rust-memory
measure: measure-build
	python3 checks/measure.py

.PHONY: fleet-build fleet
fleet-build:
	mkdir -p build
	CGO_ENABLED=0 go build -o build/go-fleet ./cmd/fleet
	cd rust && cargo build --release --locked --features measure-alloc --example fleet && cp target/release/examples/fleet ../build/rust-fleet
fleet: fleet-build
	python3 checks/fleet.py

.PHONY: union-bench
union-bench:
	go test -run '^TestUnionExperiment$$' -bench '^BenchmarkUnionExperiment$$' -benchmem -benchtime=100ms -cpu=1 -count=3 .

.PHONY: schedule-examples
schedule-examples: native
	python3 checks/schedule_examples.py

.PHONY: recurrence-build recurrence-check
recurrence-build:
	mkdir -p build
	CGO_ENABLED=0 go build -o build/go-recurrence ./cmd/recurrence
	cd rust && cargo build --release --locked --example recurrence && cp target/release/examples/recurrence ../build/rust-recurrence
recurrence-check: recurrence-build
	python3 generate.py 2026 > transition_cases.txt
	python3 checks/recurrence.py --transitions
	python3 -B checks/seek.py
	python3 -B checks/clock.py

.PHONY: measure-recurrence measure-work recurrence-measure-build
recurrence-measure-build:
	mkdir -p build
	CGO_ENABLED=0 go build -o build/go-measure-recurrence ./cmd/measure-recurrence
	cd rust && cargo build --locked --release --example measure_recurrence && cp target/release/examples/measure_recurrence ../build/rust-measure-recurrence
	cd rust && cargo build --locked --release --features measure-alloc --example measure_recurrence && cp target/release/examples/measure_recurrence ../build/rust-memory-recurrence
measure-recurrence: recurrence-measure-build
	python3 checks/measure_recurrence.py
measure-work: recurrence-measure-build
	python3 checks/measure_recurrence.py --work

.PHONY: rust-package-check
rust-package-check:
	cargo fmt --manifest-path rust/Cargo.toml --check
	cargo clippy --manifest-path rust/Cargo.toml --locked --all-targets --all-features -- -D warnings
	RUSTDOCFLAGS="-D warnings" cargo doc --manifest-path rust/Cargo.toml --locked --no-deps
	cargo package --locked --manifest-path rust/Cargo.toml --target-dir build/rust-dist
	@id=$$(cargo pkgid --manifest-path rust/Cargo.toml) && \
		cargo test --offline --locked --target-dir rust/target \
		--manifest-path "build/rust-dist/package/temporal-schedule-spec-$${id##*@}/Cargo.toml"

.PHONY: simd-check
simd-check:
	bash experiments/simd/build.sh
	python3 experiments/simd/run.py --check
	python3 experiments/go-simd/build.py
	python3 experiments/go-simd/run.py --check
	GOEXPERIMENT=simd go test -race -overlay build/avx2.json .
	GOEXPERIMENT=simd go test -race -overlay build/avx512.json .
