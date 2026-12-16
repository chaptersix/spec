// Linux process-level experiment with predecoded ScheduleSpec protobufs.
package main

import (
	"bufio"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	s "github.com/chaptersix/spec"
	schedulepb "go.temporal.io/api/schedule/v1"
	"google.golang.org/protobuf/encoding/protojson"
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}
func snapshot(stage string) {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	b, err := os.ReadFile("/proc/self/smaps_rollup")
	check(err)
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "Rss:") {
			fmt.Printf("%s,%s,%d,%d,%d,%d\n", stage, strings.Fields(line)[1], m.HeapAlloc, m.HeapInuse-m.HeapAlloc, m.NumGC, m.PauseTotalNs)
			return
		}
	}
	panic("RSS unavailable")
}
func main() {
	runtime.GOMAXPROCS(1)
	snapshot("empty")
	in := bufio.NewScanner(os.Stdin)
	var inputs []*schedulepb.ScheduleSpec
	for in.Scan() {
		var spec schedulepb.ScheduleSpec
		check(protojson.Unmarshal(in.Bytes(), &spec))
		inputs = append(inputs, &spec)
	}
	check(in.Err())
	plans := make([]*s.CompiledSpec, len(inputs))
	snapshot("inputs")
	builder := s.NewSpecBuilder(func() int { return 0 }, func() int { return 0 })
	after := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, phase := range []string{"cold", "warm", "half", "refill"} {
		if phase == "half" {
			for i := 0; i < len(plans); i += 2 {
				plans[i] = nil
			}
		} else {
			var checksum int64
			var a, b runtime.MemStats
			runtime.ReadMemStats(&a)
			start := time.Now()
			for i, p := range plans {
				if p == nil {
					var err error
					p, err = builder.NewCompiledSpec(inputs[i])
					check(err)
					plans[i] = p
				}
				r, err := p.GetNextTime("namespace-schedule", after)
				check(err)
				if r.Next.IsZero() {
					panic("empty schedule")
				}
				checksum += r.Next.Unix()
			}
			elapsed := time.Since(start)
			runtime.ReadMemStats(&b)
			fmt.Printf("pass,%s,%d,%d,%d,%d\n", phase, elapsed.Nanoseconds(), checksum, b.NumGC-a.NumGC, b.PauseTotalNs-a.PauseTotalNs)
		}
		snapshot(phase)
	}
	runtime.KeepAlive(inputs)
	runtime.KeepAlive(plans)
}
