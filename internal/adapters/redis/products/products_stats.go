package products

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/forest-shadow/hm-cached-products/internal/adapters/redis"
	"github.com/forest-shadow/hm-cached-products/internal/application"
	"github.com/forest-shadow/hm-cached-products/internal/product"
)

// Stats uses cache-aside for each product and time window.
func (c *CachedProducts) Stats(ctx context.Context, id int64, window string, cutoff *time.Time) (product.Stats, error) {
	const op = "products.CachedProducts.Stats"
	if !validStatsWindow(window) {
		return product.Stats{}, application.ErrInvalidWindow
	}
	key := c.keys.stats(id, window)
	value, err := c.cache.Get(ctx, key)
	cacheWritable := true
	switch {
	case err == nil:
		var found product.Stats
		if json.Unmarshal(value, &found) == nil && found.ProductID == id && found.Window == window {
			c.recordCacheEvent("stats", "get", "hit")
			return found, nil
		}
		c.recordCacheEvent("stats", "get", "error")
	case errors.Is(err, redis.ErrNotFound):
		c.recordCacheEvent("stats", "get", "miss")
	default:
		c.recordCacheEvent("stats", "get", "error")
		cacheWritable = false
	}
	if err := ctx.Err(); err != nil {
		return product.Stats{}, err
	}

	loadCtx, cancel := context.WithTimeout(ctx, c.config.LoadTimeout)
	defer cancel()
	found, err := c.stats.Stats(loadCtx, id, window, cutoff)
	if err != nil {
		return product.Stats{}, fmt.Errorf("%s: load product statistics: %w", op, err)
	}
	found.Window = window
	if cacheWritable && ctx.Err() == nil {
		c.fill(ctx, "stats", key, found, c.config.StatsTTL)
	}
	return found, nil
}
