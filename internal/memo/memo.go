// Package memo keeps the results of pure functions the pane calls for every line of every frame.
package memo

import "sync"

// Cache holds a function's results by argument, forgetting them all once it holds limit of them.
type Cache[K comparable, V any] struct {
	limit   int
	mu      sync.Mutex
	results map[K]V
}

func New[K comparable, V any](limit int) *Cache[K, V] {
	return &Cache[K, V]{limit: limit, results: map[K]V{}}
}

// Get is f(key), from the cache when it was worked out before.
func (c *Cache[K, V]) Get(key K, f func(K) V) V {
	c.mu.Lock()
	result, ok := c.results[key]
	c.mu.Unlock()
	if ok {
		return result
	}
	result = f(key)
	c.mu.Lock()
	if len(c.results) >= c.limit {
		clear(c.results)
	}
	c.results[key] = result
	c.mu.Unlock()
	return result
}
