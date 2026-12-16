// Single-query companion to checks/measure_recurrence.py.
package main

import (
	"fmt"
	"os"
	"runtime"
	"time"

	s "github.com/chaptersix/spec"
	"github.com/chaptersix/spec/recurrence"
	schedulepb "go.temporal.io/api/schedule/v1"
	"google.golang.org/protobuf/encoding/protojson"
)

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func main() {
	runtime.GOMAXPROCS(1)
	mode, raw := os.Args[1], os.Args[2]
	after := must(time.Parse(time.RFC3339, os.Args[3]))
	want := must(time.Parse(time.RFC3339, os.Args[4]))
	if len(os.Args) == 6 && os.Args[5] == "--work" {
		if mode == "rrule" {
			work(func() *recurrence.Plan { return must(recurrence.Compile(raw)) }, func(p *recurrence.Plan) time.Time {
				t, ok := p.Next(after)
				if !ok {
					panic("unexpected exhaustion")
				}
				return t
			}, want)
		} else {
			work(func() *s.Document { return must(s.CompileJSON(raw)) }, func(p *s.Document) time.Time {
				return must(p.Iterator("", after).Next()).Next
			}, want)
		}
		return
	}
	if mode == "rrule" {
		compile := func() *recurrence.Plan { return must(recurrence.Compile(raw)) }
		p := compile()
		run(compile, func() time.Time { return must(p.Preview(after, 1))[0] }, want)
		single := func() time.Time {
			t, ok := p.Next(after)
			if !ok {
				panic("unexpected exhaustion")
			}
			return t
		}
		if !single().Equal(want) {
			panic("single result differs from reference")
		}
		measure("single", single)
		measure("compile_and_next", func() time.Time { return must(compile().Preview(after, 1))[0] })
		return
	}
	data := []byte(raw)
	compile := func() *s.CompiledSpec {
		var spec schedulepb.ScheduleSpec
		if err := protojson.Unmarshal(data, &spec); err != nil {
			panic(err)
		}
		switch mode {
		case "default":
			return must(s.Compile(&spec))
		case "shift":
			return must(s.CompileWithDST(&spec, s.FoldBoth, s.GapShiftForward))
		default:
			panic(mode)
		}
	}
	p := compile()
	run(compile, func() time.Time { return must(p.Iterator("", after).Next()).Next }, want)
}

func run[T any](compile func() T, next func() time.Time, want time.Time) {
	if t := next(); !t.Equal(want) {
		panic(fmt.Sprintf("got %v, want %v", t, want))
	}
	measure("compile", compile)
	measure("next", next)
}

func measure[T any](op string, f func() T) {
	runtime.KeepAlive(f())
	runtime.GC()
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	var n uint64
	start := time.Now()
	for n < 3 || time.Since(start) < 60*time.Millisecond {
		runtime.KeepAlive(f())
		n++
	}
	ns := uint64(time.Since(start))
	runtime.ReadMemStats(&b)
	fmt.Println(op, ns/n, (b.TotalAlloc-a.TotalAlloc)/n, (b.Mallocs-a.Mallocs)/n)
}

// The source is shared. Hold the same plans across the first lookup and GC.
func work[T any](compile func() T, next func(T) time.Time, want time.Time) {
	measure("compile", compile)
	const n = 128
	var before, startMem, endMem, retained runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	plans := make([]T, n)
	for i := range plans {
		plans[i] = compile()
	}
	runtime.GC()
	runtime.ReadMemStats(&startMem)
	start := time.Now()
	for _, p := range plans {
		if !next(p).Equal(want) {
			panic("wrong first lookup")
		}
	}
	elapsed := time.Since(start).Nanoseconds()
	runtime.ReadMemStats(&endMem)
	runtime.GC()
	runtime.ReadMemStats(&retained)
	runtime.KeepAlive(plans)
	fmt.Println("first", elapsed/n, (endMem.TotalAlloc-startMem.TotalAlloc)/n, (endMem.Mallocs-startMem.Mallocs)/n)
	fmt.Println("retained", (int64(retained.HeapAlloc)-int64(before.HeapAlloc))/n)
	measure("warm", func() time.Time { return next(plans[0]) })
}
