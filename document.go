package scheduler

import (
	"errors"
	schedulepb "go.temporal.io/api/schedule/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"time"
)

// Document keeps the exact JSON source alongside a private, derived plan.
// Re-encoding a protobuf would lose formatting, aliases and explicit defaults.
type Document struct {
	raw  string
	plan *CompiledSpec
}

func CompileJSON(raw string) (*Document, error) {
	return CompileOptions{}.CompileJSON(raw)
}

// CompileJSON preserves the source while applying the selected policies.
func (o CompileOptions) CompileJSON(raw string) (*Document, error) {
	var s schedulepb.ScheduleSpec
	if err := protojson.Unmarshal([]byte(raw), &s); err != nil {
		return nil, &SpecError{"spec", err}
	}
	cs, err := o.Compile(&s)
	if err != nil {
		return nil, err
	}
	return &Document{raw, cs}, nil
}
func (d *Document) Source() string { return d.raw }
func (d *Document) Iterator(seed string, after time.Time) *Iterator {
	return d.plan.Iterator(seed, after)
}
func (d *Document) VerifyAfter(seed string, after time.Time) (GetNextTimeResult, error) {
	return d.plan.VerifyAfter(seed, after)
}

// ErrorCode is shared with the native Rust CLI.
func ErrorCode(err error) string {
	switch {
	case errors.Is(err, ErrInvalidSpec):
		return "invalid_spec"
	case errors.Is(err, ErrNoMatch):
		return "no_match"
	case errors.Is(err, ErrComputeLimitExceeded):
		return "search_limit"
	default:
		return "invalid_request"
	}
}
