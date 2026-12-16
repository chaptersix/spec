package recurrence

import (
	"fmt"

	"time"

	"github.com/chaptersix/spec/internal/wall"
)

func loadZone(name string) (*time.Location, error) {
	if !wall.PortableName(name) {
		return nil, fmt.Errorf("unsupported timezone %q", name)
	}
	return time.LoadLocation(name)
}

func resolveWall(label time.Time, zone *time.Location) (time.Time, bool) {
	first, _, ok := wall.Bounds(label, zone)
	return first, ok
}
