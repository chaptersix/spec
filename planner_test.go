package scheduler

import (
	schedulepb "go.temporal.io/api/schedule/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"slices"
	"testing"
	"time"
)

func TestPendingAcrossUpdate(t *testing.T) {
	s := &schedulepb.ScheduleSpec{CronString: []string{"@every 15m"}, Jitter: durationpb.New(10 * time.Minute)}
	start := time.Unix(1800000000, 0).UTC()
	p, err := NewPlanner(s, "seed", start)
	if err != nil {
		t.Fatal(err)
	}
	original := p.spec
	expected, err := p.Preview(start, 20)
	if err != nil || len(expected) != 20 {
		t.Fatal(err)
	}
	pending := expected[0]
	mid := pending.Nominal.Add(pending.Next.Sub(pending.Nominal) / 2)
	if !mid.After(pending.Nominal) {
		t.Fatal("fixture needs positive jitter")
	}
	for range 3 {
		if err = p.Update(proto.CloneOf(s), mid); err != nil || p.spec != original {
			t.Fatal("unnecessary invalidation", err)
		}
		if got, e := p.Advance(mid, 5); e != nil || len(got) != 0 || p.Cursor() != start {
			t.Fatal(got, e)
		}
		if got, e := p.Preview(mid, 1); e != nil || !slices.Equal(got, expected[:1]) {
			t.Fatal(got, e)
		}
	}
	var all []GetNextTimeResult
	for range 7 {
		got, e := p.Advance(expected[19].Next, 3)
		if e != nil {
			t.Fatal(e)
		}
		all = append(all, got...)
		p, err = NewPlanner(s, "seed", p.Cursor())
		if err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(all, expected) {
		t.Fatal("chunk/restart mismatch")
	}
	s.CronString[0] = "invalid"
	if p.Update(s, mid) == nil || p.Cursor() != expected[19].Next {
		t.Fatal("failed update changed progress")
	}
	s.CronString[0] = "@every 1h"
	if p.Update(s, mid) != nil || p.Cursor() != expected[19].Next {
		t.Fatal("rewound cursor")
	}
}
