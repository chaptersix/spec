package scheduler

import (
	"strings"
	"sync"
	"time"
)

// Standalone equivalent of the worker builder's bounded named-zone cache.
// Use Temporal's existing cache when integrating. Never key custom TZif by name.
const zoneCapacity = 1000

type zoneEntry struct {
	loc     *time.Location
	err     error
	expires time.Time
}
type zoneCache struct {
	mu      sync.Mutex
	entries map[string]zoneEntry
}

func (c *zoneCache) load(name string, now time.Time) (*time.Location, error) {
	c.mu.Lock()
	entry, ok := c.entries[name]
	c.mu.Unlock()
	if ok && now.Before(entry.expires) {
		return entry.loc, entry.err
	}
	// A slow filesystem lookup must not serialize unrelated schedules.
	// Avoid retaining the entire cron expression backing a TZ= substring.
	key := strings.Clone(name)
	loc, err := time.LoadLocation(key)
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.entries[name]; ok && now.Before(e.expires) {
		return e.loc, e.err
	}
	if c.entries == nil {
		c.entries = make(map[string]zoneEntry)
	}
	if _, found := c.entries[name]; !found && len(c.entries) >= zoneCapacity {
		for k := range c.entries {
			delete(c.entries, k)
			break
		}
	}
	c.entries[key] = zoneEntry{loc, err, now.Add(24 * time.Hour)}
	return loc, err
}
