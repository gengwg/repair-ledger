package slackbridge

import (
	"testing"
	"time"
)

func TestEnvelopeCacheDuplicateAndExpiry(t *testing.T) {
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	cache := NewEnvelopeCache(func() time.Time { return now })
	if cache.SeenOrAdd("envelope-1") {
		t.Fatal("first envelope was reported as duplicate")
	}
	if !cache.SeenOrAdd("envelope-1") {
		t.Fatal("second envelope was not deduplicated")
	}
	now = now.Add(2 * time.Hour)
	if cache.SeenOrAdd("envelope-1") {
		t.Fatal("expired envelope remained deduplicated")
	}
}

func TestEnvelopeCacheCapacityEviction(t *testing.T) {
	cache := NewEnvelopeCache(time.Now)
	for i := range envelopeCacheCapacity {
		if cache.SeenOrAdd(string(rune(i))) {
			t.Fatal("new envelope was reported as duplicate")
		}
	}
	if got := len(cache.entries); got != envelopeCacheCapacity {
		t.Fatalf("cache size=%d, want %d", got, envelopeCacheCapacity)
	}
	cache.SeenOrAdd("overflow")
	if got := len(cache.entries); got != envelopeCacheCapacity {
		t.Fatalf("cache grew beyond capacity: %d", got)
	}
	if _, ok := cache.entries[string(rune(0))]; ok {
		t.Fatal("oldest envelope was not evicted")
	}
}

func TestEnvelopeCacheRejectsEmptyID(t *testing.T) {
	cache := NewEnvelopeCache(time.Now)
	if !cache.SeenOrAdd("") {
		t.Fatal("empty envelope ID must not enter the cache")
	}
	if got := len(cache.entries); got != 0 {
		t.Fatalf("cache contains %d entries after empty ID", got)
	}
}
