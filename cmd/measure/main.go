// Native, single-process measurements. One JSON spec per invocation.
package main

import (
	"encoding/json"
	"fmt"
	s "github.com/chaptersix/spec"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type row struct {
	Nominal, Next       string
	ComputeLimitWarning bool
}

func compile(raw string) *s.Document {
	d, err := s.CompileJSON(raw)
	if err != nil {
		panic(err)
	}
	return d
}
func main() {
	runtime.GOMAXPROCS(1)
	data, err := os.ReadFile(os.Args[1])
	if err != nil {
		panic(err)
	}
	raw := string(data)
	after, err := time.Parse(time.RFC3339, os.Args[2])
	if err != nil {
		panic(err)
	}
	d := compile(raw)
	batch := func(n int, format bool) []row {
		it := d.Iterator("benchmark-seed", after)
		var rows []row
		if format {
			rows = make([]row, 0, n)
		}
		for range n {
			r, e := it.Next()
			if e != nil || r.Next.IsZero() {
				panic("incomplete batch")
			}
			if format {
				rows = append(rows, row{r.Nominal.Format(time.RFC3339Nano), r.Next.Format(time.RFC3339Nano), r.ComputeLimitWarning})
			}
		}
		return rows
	}
	if len(os.Args) > 3 {
		json.NewEncoder(os.Stdout).Encode(batch(100, true))
		return
	}
	measure("compile", func() { runtime.KeepAlive(compile(raw)) })
	measure("one", func() { runtime.KeepAlive(batch(1, true)) })
	measure("batch", func() { runtime.KeepAlive(batch(100, true)) })
	measure("numeric", func() { batch(1, false) })
	measure("stream", func() { batch(100, false) })
	const n = 512
	held := make([]*s.Document, n)
	var a, b runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&a)
	for i := range held {
		held[i] = compile(strings.Clone(raw))
	}
	runtime.GC()
	runtime.ReadMemStats(&b)
	runtime.KeepAlive(held)
	fmt.Println("retained", (int64(b.HeapAlloc)-int64(a.HeapAlloc))/n+strconv.IntSize/8)
}
func measure(name string, f func()) {
	f()
	runtime.GC()
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	n := 0
	start := time.Now()
	for time.Since(start) < 60*time.Millisecond || n < 3 {
		f()
		n++
	}
	elapsed := time.Since(start)
	runtime.ReadMemStats(&b)
	fmt.Println(name, elapsed.Nanoseconds()/int64(n), (b.TotalAlloc-a.TotalAlloc)/uint64(n), (b.Mallocs-a.Mallocs)/uint64(n))
}
