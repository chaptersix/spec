package preview

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
	_ "time/tzdata"

	scheduler "github.com/chaptersix/spec"
)

func Run(input string, options scheduler.CompileOptions) (out any, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("invalid schedule: %v", r)
		}
	}()
	var req struct {
		Spec  json.RawMessage
		After *time.Time
		Seed  string
		Count int
	}
	if err = json.Unmarshal([]byte(input), &req); err != nil {
		return nil, err
	}
	if req.After == nil || req.Count < 1 || req.Count > 100 {
		return nil, errors.New("provide after in RFC3339 and count from 1 to 100")
	}
	cs, err := options.CompileJSON(string(req.Spec))
	if err != nil {
		return nil, err
	}
	times := make([]scheduler.GetNextTimeResult, 0, req.Count)
	cursor := *req.After
	it := cs.Iterator(req.Seed, cursor)
	for len(times) < req.Count {
		r, e := it.Next()
		if e != nil {
			return nil, e
		}
		if r.Next.IsZero() {
			break
		}
		if !r.Next.After(cursor) {
			return nil, errors.New("schedule failed to advance")
		}
		times = append(times, r)
		cursor = r.Next
	}
	if len(times) == 0 {
		return nil, scheduler.ErrNoMatch
	}
	return times, nil
}
