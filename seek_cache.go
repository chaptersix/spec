package scheduler

import (
	"context"
	"time"
)

// SeekCache reuses completed searches on one immutable plan. Give each
// concurrent caller its own cache. Do not copy a cache after first use.
type SeekCache struct {
	plan      *CompiledSpec
	entries   []seekEntry
	next      int
	limits    searchLimits
	jitterBuf []byte
}

type seekEntry struct {
	after     int64
	candidate seekCandidate
}

// NewSeekCache allocates space for up to slots recent searches. Use a small
// count for overlapping reads. Zero or negative slots disable caching.
func (cs *CompiledSpec) NewSeekCache(slots int) *SeekCache {
	return &SeekCache{plan: cs, entries: make([]seekEntry, 0, max(0, slots))}
}

// NewSeekCache binds a single-owner seek cache to this document's plan.
func (d *Document) NewSeekCache(slots int) *SeekCache {
	return d.plan.NewSeekCache(slots)
}

// Seek returns the same result as GetNextTime, including warnings on exhaustion.
// Cursors can move in either direction and seeds can change between calls.
func (c *SeekCache) Seek(after time.Time, seed string) (GetNextTimeResult, error) {
	return c.SeekContext(context.Background(), after, seed)
}

// SeekContext discards interrupted searches. Retry with the same cursor.
func (c *SeekCache) SeekContext(ctx context.Context, after time.Time, seed string) (GetNextTimeResult, error) {
	if cap(c.entries) == 0 {
		return c.plan.GetNextTimeContext(ctx, seed, after)
	}
	if err := ctx.Err(); err != nil {
		return GetNextTimeResult{}, err
	}

	// Builder callbacks may change between requests. Sample once, including
	// on a hit, and use that same policy for every part of this search.
	limits := c.plan.searchLimits()
	if limits != c.limits {
		c.entries = c.entries[:0]
		c.next = 0
		c.limits = limits
	}
	key := after.Unix()
	candidate, hit := c.lookup(key)
	var err error
	if !hit {
		candidate, err = c.plan.findCandidate(contextStop(ctx), after, nil, limits)
	}
	result := c.plan.resolveCandidate(candidate, seed, &c.jitterBuf)
	if cause := ctx.Err(); cause != nil {
		return GetNextTimeResult{}, cause
	}
	if !hit && err == nil {
		entry := seekEntry{after: key, candidate: candidate}
		if len(c.entries) < cap(c.entries) {
			c.entries = append(c.entries, entry)
		} else {
			c.entries[c.next] = entry
			c.next = (c.next + 1) % len(c.entries)
		}
	}
	return result, err
}

func (c *SeekCache) lookup(key int64) (seekCandidate, bool) {
	for _, entry := range c.entries {
		item := entry.candidate
		if key == entry.after {
			return item, true
		}
		if key < entry.after || (!item.nominal.IsZero() && key >= item.nominal.Unix()) {
			continue
		}
		// A later cursor can only reduce rejections. A warned terminal or
		// sparse seek needs a fresh count. Dense UTC has one raw tick per
		// second, so the distance to nominal gives the exact threshold.
		if item.warning {
			if !c.plan.denseUTC || item.nominal.IsZero() {
				continue
			}
			threshold := c.limits.warn
			if threshold <= 0 {
				threshold = DefaultWarnIterations
			}
			item.warning = item.nominal.Unix()-key > int64(threshold)
		}
		return item, true
	}
	return seekCandidate{}, false
}

// Iterator walks forward using this cache. Serialize it with other cache users.
func (c *SeekCache) Iterator(seed string, after time.Time) *Iterator {
	if cap(c.entries) == 0 {
		return c.plan.Iterator(seed, after)
	}
	return &Iterator{spec: c.plan, after: after, seed: seed, cache: c}
}
