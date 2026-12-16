.PHONY: test native
interval.wasm: interval.rs
	rustc --edition=2021 --target wasm32-unknown-unknown --crate-type cdylib -C opt-level=s -C strip=symbols -o $@ $<
libinterval.a: interval.rs
	rustc --edition=2021 --crate-type lib --emit=obj -C embed-bitcode=no -C opt-level=3 -C panic=abort -o interval.o $<
	rm -f $@
	ar rcs $@ interval.o
test: interval.wasm
	CGO_ENABLED=0 go test -bench . -benchmem -benchtime=250ms
native: interval.wasm libinterval.a
	CGO_ENABLED=1 go test -tags native -bench . -benchmem -benchtime=250ms
