// Experimental preview protocol for iCalendar fragments or native DST selection.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	s "github.com/chaptersix/spec"
	"github.com/chaptersix/spec/recurrence"
	schedulepb "go.temporal.io/api/schedule/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"os"
	"strings"
	"time"
)

type request struct {
	Ical  *string         `json:"ical"`
	Spec  json.RawMessage `json:"spec"`
	Fold  *string         `json:"fold"`
	Gap   *string         `json:"gap"`
	After *time.Time      `json:"after"`
	Count int             `json:"count"`
}

func preview(line string, single, portable bool) ([]time.Time, error) {
	var q request
	dec := json.NewDecoder(strings.NewReader(line))
	dec.DisallowUnknownFields()
	if !json.Valid([]byte(line)) || dec.Decode(&q) != nil || q.After == nil || q.Count < 1 || q.Count > 100 {
		return nil, errors.New("invalid request or cursor, count must be 1..100")
	}
	if q.Ical != nil {
		if q.Spec != nil || q.Fold != nil || q.Gap != nil {
			return nil, errors.New("ical cannot be combined with native options")
		}
		p, err := recurrence.Compile(*q.Ical)
		if err != nil {
			return nil, err
		}
		if p.Source() != *q.Ical {
			panic("compiled fragment changed")
		}
		if !single {
			return p.Preview(*q.After, q.Count)
		}
		rows := make([]time.Time, 0, q.Count)
		cursor := *q.After
		for range q.Count {
			t, ok := p.Next(cursor)
			if !ok {
				break
			}
			rows = append(rows, t)
			cursor = t
		}
		return rows, nil
	}
	if q.Spec == nil || q.Fold == nil {
		return nil, errors.New("provide ical or spec and fold")
	}
	mode, ok := map[string]s.FoldPolicy{"both": s.FoldBoth, "earlier": s.FoldEarlier, "later": s.FoldLater, "skip": s.FoldSkip}[*q.Fold]
	if !ok {
		return nil, errors.New("unknown fold policy")
	}
	var spec schedulepb.ScheduleSpec
	if err := protojson.Unmarshal(q.Spec, &spec); err != nil {
		return nil, err
	}
	gap := s.GapSkip
	if q.Gap != nil {
		gap, ok = map[string]s.GapPolicy{"skip": s.GapSkip, "shift_forward": s.GapShiftForward, "shift_backward": s.GapShiftBackward, "next_valid": s.GapNextValid}[*q.Gap]
		if !ok {
			return nil, errors.New("unknown gap policy")
		}
	}
	p, err := (s.CompileOptions{PortableZones: portable, Fold: mode, Gap: gap}).Compile(&spec)
	if err != nil {
		return nil, err
	}
	it := p.Iterator("", *q.After)
	out := make([]time.Time, 0, q.Count)
	for range q.Count {
		r, err := it.Next()
		if err != nil {
			return nil, err
		}
		if r.Next.IsZero() {
			break
		}
		out = append(out, r.Next.UTC())
	}
	return out, nil
}
func main() {
	single := flag.Bool("single", false, "use scalar recurrence lookups")
	portable := flag.Bool("portable", false, "use portable native timezone rules")
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(nil, 8<<20)
	enc := json.NewEncoder(os.Stdout)
	for in.Scan() {
		rows, err := preview(in.Text(), *single, *portable)
		var result any = rows
		if err != nil || len(rows) == 0 {
			code := "invalid_spec"
			if err == nil {
				err = s.ErrNoMatch
			}
			if errors.Is(err, s.ErrNoMatch) {
				code = "no_match"
			}
			result = map[string]string{"code": code, "error": err.Error()}
		}
		if err := enc.Encode(result); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	if err := in.Err(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
