package scheduler

import (
	"testing"
	"time"

	schedulepb "go.temporal.io/api/schedule/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// An explicitly empty Schedule.spec message retains presence on the wire. Repeated
// calendar fields have no independent presence once decoded.
func TestEmptySpecWireForms(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  *schedulepb.ScheduleSpec
	}{
		{`{}`, nil},
		{`{"spec":null}`, nil},
		{`{"spec":{}}`, &schedulepb.ScheduleSpec{}},
		{`{"spec":{"calendar":[]}}`, &schedulepb.ScheduleSpec{}},
		{`{"spec":{"calendar":[{}]}}`, &schedulepb.ScheduleSpec{Calendar: []*schedulepb.CalendarSpec{{}}}},
	} {
		var in, out schedulepb.Schedule
		if err := protojson.Unmarshal([]byte(tc.input), &in); err != nil {
			t.Fatal(err)
		}
		b, err := proto.Marshal(&in)
		if err != nil {
			t.Fatal(err)
		}
		if err := proto.Unmarshal(b, &out); err != nil {
			t.Fatal(err)
		}
		if !proto.Equal(out.Spec, tc.want) {
			t.Fatalf("%s decoded to %#v, want %#v", tc.input, out.Spec, tc.want)
		}
	}
}

func TestEmptyCalendarEntryStillMatchesMidnight(t *testing.T) {
	cs, err := Compile(&schedulepb.ScheduleSpec{Calendar: []*schedulepb.CalendarSpec{{}}})
	if err != nil {
		t.Fatal(err)
	}
	after := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	r, err := cs.GetNextTime("", after)
	if err != nil || !r.Next.Equal(after.Add(24*time.Hour)) {
		t.Fatalf("next %v, error %v", r.Next, err)
	}
}
