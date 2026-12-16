//go:build cgo && native

package ports

import "testing"

func TestNative(t *testing.T) { check(t, nativeNext) }
func BenchmarkNative(b *testing.B) {
	for b.Loop() {
		nativeNext(1772953199, 3600, 76)
	}
}
