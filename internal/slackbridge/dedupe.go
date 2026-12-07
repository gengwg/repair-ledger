package slackbridge

import (
	"sync"
	"time"
)

const (
	envelopeCacheCapacity = 4096
	envelopeCacheTTL      = time.Hour
)

type EnvelopeCache struct {
	mu      sync.Mutex
	now     func() time.Time
	entries map[string]time.Time
	oldest  []string
}

func NewEnvelopeCache(now func() time.Time) *EnvelopeCache {
	return &EnvelopeCache{
		now:     now,
		entries: map[string]time.Time{},
		oldest:  []string{},
	}
}

func (c *EnvelopeCache) SeenOrAdd(id string) bool {
	if id == "" {
		return true
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	c.prune(now)
	if _, exists := c.entries[id]; exists {
		return true
	}
	if len(c.entries) >= envelopeCacheCapacity {
		c.evictOldest()
	}
	c.entries[id] = now.Add(envelopeCacheTTL)
	c.oldest = append(c.oldest, id)
	return false
}

func (c *EnvelopeCache) prune(now time.Time) {
	for len(c.oldest) > 0 {
		id := c.oldest[0]
		expires, exists := c.entries[id]
		if exists && now.Before(expires) {
			return
		}
		delete(c.entries, id)
		c.oldest = c.oldest[1:]
	}
}

func (c *EnvelopeCache) evictOldest() {
	if len(c.oldest) == 0 {
		return
	}
	delete(c.entries, c.oldest[0])
	c.oldest = c.oldest[1:]
}
