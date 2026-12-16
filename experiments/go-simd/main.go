// Measure complete numeric seeks and compilation on one compiled Go spec.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	scheduler "github.com/chaptersix/spec"
)

func measure(label string, group int, f func()) {
	f()
	runtime.GC()
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	start := time.Now()
	n := 0
	for n < 3 || time.Since(start) < 50*time.Millisecond {
		for range group {
			f()
		}
		n += group
	}
	elapsed := time.Since(start)
	runtime.ReadMemStats(&b)
	fmt.Printf("%s %.3f %d %d\n", label, float64(elapsed.Nanoseconds())/float64(n), (b.TotalAlloc-a.TotalAlloc)/uint64(n), (b.Mallocs-a.Mallocs)/uint64(n))
}

func main() {
	runtime.GOMAXPROCS(1)
	data, err := os.ReadFile(os.Args[1])
	if err != nil {
		panic(err)
	}
	after, err := time.Parse(time.RFC3339Nano, os.Args[2])
	if err != nil {
		panic(err)
	}
	raw := string(data)
	compile := func(input string) *scheduler.Document {
		d, err := scheduler.CompileJSON(input)
		if err != nil {
			panic(err)
		}
		return d
	}
	plan := compile(raw)
	var cursors [256]time.Time
	for i := range cursors {
		cursors[i] = after.Add(time.Duration((i*7919)%604800) * time.Second)
	}
	if len(os.Args) > 3 {
		it := plan.Iterator("benchmark-seed", after)
		var events []scheduler.GetNextTimeResult
		for range 100 {
			e, err := it.Next()
			if err != nil || e.Next.IsZero() {
				panic("incomplete preview")
			}
			events = append(events, e)
		}
		for _, t := range cursors {
			e, err := plan.Iterator("benchmark-seed", t).Next()
			if err != nil || e.Next.IsZero() {
				panic("invalid seek")
			}
			events = append(events, e)
		}
		if err := json.NewEncoder(os.Stdout).Encode(events); err != nil {
			panic(err)
		}
		return
	}
	measure("compile", 1, func() { runtime.KeepAlive(compile(raw)) })
	measure("seek", 128, func() {
		e, err := plan.Iterator("benchmark-seed", after).Next()
		if err != nil || e.Next.IsZero() {
			panic("unexpected exhaustion")
		}
		runtime.KeepAlive(e)
	})
	idx := 0
	measure("rotate", 256, func() {
		e, err := plan.Iterator("benchmark-seed", cursors[idx]).Next()
		idx = (idx + 1) & 255
		if err != nil || e.Next.IsZero() {
			panic("unexpected exhaustion")
		}
		runtime.KeepAlive(e)
	})
	var a, b runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&a)
	held := make([]*scheduler.Document, 64)
	for i := range held {
		held[i] = compile(strings.Clone(raw))
	}
	runtime.GC()
	runtime.ReadMemStats(&b)
	runtime.KeepAlive(held)
	runtime.KeepAlive(raw)
	fmt.Println("retained", (int64(b.HeapAlloc)-int64(a.HeapAlloc))/int64(len(held)))
}
