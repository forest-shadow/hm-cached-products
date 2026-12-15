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

// Stats returns cached statistics or loads them from the source on a miss.
// With singleflight enabled, requests for the same product and window share a load;
// different products and windows load independently. Source errors are not cached.
func (c *CachedProducts) Stats(ctx context.Context, id int64, window string, cutoff *time.Time) (product.Stats, error) {
	const op = "products.CachedProducts.Stats"

	if !validStatsWindow(window) {
		return product.Stats{}, fmt.Errorf("%s: %w", op, application.ErrInvalidWindow)
	}
	if err := ctx.Err(); err != nil {
		return product.Stats{}, fmt.Errorf("%s: %w", op, err)
	}

	found, initialStatus := c.lookupStats(ctx, id, window)
	c.recordInitialCacheRead("stats", initialStatus)
	if err := ctx.Err(); err != nil {
		return product.Stats{}, fmt.Errorf("%s: %w", op, err)
	}
	if initialStatus == cacheReadHit {
		return found, nil
	}

	key := c.keys.stats(id, window)
	found, err := loadWithSingleflight(c, ctx, key, func(loadCtx context.Context) (product.Stats, error) {
		latestStatus := initialStatus
		if c.config.Singleflight.Enabled {
			// Another loader may have filled the cache while this request joined the group.
			cached, status := c.lookupStats(loadCtx, id, window)
			if status == cacheReadHit {
				return cached, nil
			}
			latestStatus = status
		}
		policy := fillAllowed
		if initialStatus == cacheReadFailed || latestStatus == cacheReadFailed {
			policy = fillForbidden
		}
		return loadWithDistributedLock(c, loadCtx, key, "stats", policy,
			func(checkCtx context.Context) (product.Stats, cacheReadStatus) {
				return c.lookupStats(checkCtx, id, window)
			},
			func(sourceCtx context.Context, policy fillPolicy) (product.Stats, error) {
				if err := sourceCtx.Err(); err != nil {
					return product.Stats{}, err
				}
				loaded, err := c.loadStatsFromSource(sourceCtx, id, window, cutoff)
				if err != nil {
					return product.Stats{}, err
				}
				if err := sourceCtx.Err(); err != nil {
					return product.Stats{}, err
				}
				// The lease, like the local flight, covers the complete fill.
				if policy == fillAllowed {
					c.fill(sourceCtx, "stats", key, loaded, c.config.StatsTTL)
				}
				return loaded, nil
			})
	})
	if err != nil {
		return product.Stats{}, fmt.Errorf("%s: %w", op, err)
	}
	return found, nil
}

// lookupStats reads only Redis and validates the product ID and window in the JSON.
// The cache status distinguishes missing and invalid entries from failed lookups;
// this method never accesses the source.
func (c *CachedProducts) lookupStats(ctx context.Context, id int64, window string) (product.Stats, cacheReadStatus) {
	if ctx.Err() != nil {
		return product.Stats{}, cacheReadFailed
	}
	value, err := c.cache.Get(ctx, c.keys.stats(id, window))
	if errors.Is(err, redis.ErrNotFound) {
		return product.Stats{}, cacheReadMiss
	}
	if err != nil || ctx.Err() != nil {
		return product.Stats{}, cacheReadFailed
	}

	var found product.Stats
	if json.Unmarshal(value, &found) != nil || found.ProductID != id || found.Window != window {
		return product.Stats{}, cacheReadInvalid
	}
	return found, cacheReadHit
}

// loadStatsFromSource reads source statistics using the supplied cutoff.
// It sets the requested window on the result for validation on future cache reads.
func (c *CachedProducts) loadStatsFromSource(ctx context.Context, id int64, window string, cutoff *time.Time) (product.Stats, error) {
	const op = "products.CachedProducts.loadStatsFromSource"

	found, err := c.stats.Stats(ctx, id, window, cutoff)
	if err != nil {
		return product.Stats{}, fmt.Errorf("%s: load product statistics: %w", op, err)
	}
	found.Window = window
	return found, nil
}
