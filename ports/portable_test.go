package ports

import (
	"context"
	"github.com/tetratelabs/wazero"
	"os"
	"testing"
)

func check(t *testing.T, next func(int64, int64, int64) int64) {
	for d := int64(1); d <= 20; d++ {
		for p := int64(0); p <= d; p++ {
			for ts := int64(-21); ts <= 42; ts++ {
				want := ts + 1
				for (want-p)%d != 0 {
					want++
				}
				if got := next(ts, d, p); got != want {
					t.Fatalf("next(%d,%d,%d)=%d want %d", ts, d, p, got, want)
				}
			}
		}
	}
}
func wasmNext(t testing.TB) func(int64, int64, int64) int64 {
	ctx := context.Background()
	rt := wazero.NewRuntime(ctx)
	t.Cleanup(func() { rt.Close(ctx) })
	data, err := os.ReadFile("interval.wasm")
	if err != nil {
		t.Fatal(err)
	}
	m, err := rt.Instantiate(ctx, data)
	if err != nil {
		t.Fatal(err)
	}
	f := m.ExportedFunction("schedule_next")
	stack := make([]uint64, 3)
	return func(ts, d, p int64) int64 {
		stack[0], stack[1], stack[2] = uint64(ts), uint64(d), uint64(p)
		if err := f.CallWithStack(ctx, stack); err != nil {
			t.Fatal(err)
		}
		return int64(stack[0])
	}
}
func TestWasm(t *testing.T) { check(t, wasmNext(t)) }
func BenchmarkWasm(b *testing.B) {
	f := wasmNext(b)
	for b.Loop() {
		f(1772953199, 3600, 76)
	}
}
func BenchmarkGo(b *testing.B) {
	for b.Loop() {
		goNext(1772953199, 3600, 76)
	}
}
func goNext(ts, d, p int64) int64 {
	q := (ts - p) / d
	if ts < p && (ts-p)%d != 0 {
		q--
	}
	return (q+1)*d + p
}
