//go:build cgo && native

package ports

/*
#cgo LDFLAGS: ${SRCDIR}/libinterval.a -ldl -lpthread -lm
#include <stdint.h>
int64_t schedule_next(int64_t, int64_t, int64_t);
*/
import "C"

func nativeNext(t, d, p int64) int64 {
	return int64(C.schedule_next(C.int64_t(t), C.int64_t(d), C.int64_t(p)))
}
