package studio

import (
	"container/list"
	"context"
	"sync"
)

type reviewCacheKey struct {
	owner, project      string
	version, generation int64
	width, height       int
	stage               string
}

type reviewCacheEntry struct {
	key    reviewCacheKey
	groups []reviewGroup
}

type reviewCache struct {
	mu      sync.Mutex
	entries list.List
}

func (a *API) reviewLayout(ctx context.Context, owner string, p Project) ([]reviewGroup, error) {
	key := reviewCacheKey{owner, p.ID, p.Version, p.Generation, p.Width, p.Height, p.Stage}
	cache := &a.reviewCache
	if groups, ok := cache.get(key); ok {
		return groups, nil
	}
	result, err := makeReviewGroups(ctx, p)
	if err != nil || len(result) > 4000 {
		return result, err
	}
	size := 0
	for _, g := range result {
		size += len(g.Arabic) + len(g.French)
	}
	if size <= 1024*1024 {
		cache.mu.Lock()
		cache.entries.PushFront(reviewCacheEntry{key, result})
		if cache.entries.Len() > 8 {
			cache.entries.Remove(cache.entries.Back())
		}
		cache.mu.Unlock()
	}
	return result, nil
}

func (c *reviewCache) get(key reviewCacheKey) ([]reviewGroup, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for element := c.entries.Front(); element != nil; element = element.Next() {
		entry := element.Value.(reviewCacheEntry)
		if entry.key == key {
			c.entries.MoveToFront(element)
			return entry.groups, true
		}
	}
	return nil, false
}
