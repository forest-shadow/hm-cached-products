package products

import (
	"context"
	"errors"
	"fmt"

	"github.com/forest-shadow/hm-cached-products/internal/adapters/redis"
	"github.com/forest-shadow/hm-cached-products/internal/application"
	"github.com/forest-shadow/hm-cached-products/internal/product"
)

// cacheReadStatus describes a cache lookup outcome independently of the stored type.
type cacheReadStatus uint8

const (
	cacheReadMiss    cacheReadStatus = iota // The key is absent; source data may be cached.
	cacheReadHit                            // A valid entry was found, including an absence marker.
	cacheReadInvalid                        // The entry is corrupt or mismatched and may be replaced.
	cacheReadFailed                         // The lookup failed or was cancelled; skip the fill.
)

// Get returns a cached product or loads it from the source on a miss.
// With singleflight enabled, concurrent requests for the same product share a load.
// Authoritative absence is also cached; Redis failures allow database fallback.
func (c *CachedProducts) Get(ctx context.Context, id int64) (product.Product, error) {
	const op = "products.CachedProducts.Get"

	if err := ctx.Err(); err != nil {
		return product.Product{}, fmt.Errorf("%s: %w", op, err)
	}

	entry, initialStatus := c.lookupProduct(ctx, id)
	c.recordInitialCacheRead("product", initialStatus)
	if err := ctx.Err(); err != nil {
		return product.Product{}, fmt.Errorf("%s: %w", op, err)
	}
	if initialStatus == cacheReadHit {
		found, err := entry.result()
		if err != nil {
			return product.Product{}, fmt.Errorf("%s: %w", op, err)
		}
		return found, nil
	}

	entry, err := loadWithSingleflight(c, ctx, c.keys.product(id), func(loadCtx context.Context) (productEntry, error) {
		latestStatus := initialStatus
		if c.config.Singleflight.Enabled {
			// Another loader may have filled the cache while this request joined the group.
			cached, status := c.lookupProduct(loadCtx, id)
			if status == cacheReadHit {
				return cached, nil
			}
			latestStatus = status
		}
		policy := fillAllowed
		if initialStatus == cacheReadFailed || latestStatus == cacheReadFailed {
			policy = fillForbidden
		}
		return loadWithDistributedLock(c, loadCtx, c.keys.product(id), "product", policy,
			func(checkCtx context.Context) (productEntry, cacheReadStatus) {
				return c.lookupProduct(checkCtx, id)
			},
			func(sourceCtx context.Context, policy fillPolicy) (productEntry, error) {
				if err := sourceCtx.Err(); err != nil {
					return productEntry{}, err
				}
				loaded, err := c.loadProductFromSource(sourceCtx, id)
				if err != nil {
					return productEntry{}, err
				}
				if err := sourceCtx.Err(); err != nil {
					return productEntry{}, err
				}
				// The lease, like the local flight, covers the complete fill.
				if policy == fillAllowed {
					c.fillProductCache(sourceCtx, id, loaded)
				}
				return loaded, nil
			})
	})
	if err != nil {
		return product.Product{}, fmt.Errorf("%s: %w", op, err)
	}
	found, err := entry.result()
	if err != nil {
		return product.Product{}, fmt.Errorf("%s: %w", op, err)
	}
	return found, nil
}

// lookupProduct reads only Redis and validates the ID, version, and absence marker.
// A valid absence marker counts as a hit. Invalid entries may be replaced with
// source data; a failed or cancelled lookup causes the fill to be skipped.
func (c *CachedProducts) lookupProduct(ctx context.Context, id int64) (productEntry, cacheReadStatus) {
	if ctx.Err() != nil {
		return productEntry{}, cacheReadFailed
	}

	value, err := c.cache.Get(ctx, c.keys.product(id))
	if errors.Is(err, redis.ErrNotFound) {
		return productEntry{}, cacheReadMiss
	}
	if err != nil || ctx.Err() != nil {
		return productEntry{}, cacheReadFailed
	}

	entry, valid := decodeProductEntry(value, id)
	if !valid {
		return productEntry{}, cacheReadInvalid
	}
	return entry, cacheReadHit
}

// recordInitialCacheRead counts only each caller's initial cache lookup.
// A leader's recheck belongs to the same request and does not add another event.
func (c *CachedProducts) recordInitialCacheRead(kind string, status cacheReadStatus) {
	switch status {
	case cacheReadHit:
		c.recordCacheEvent(kind, "get", "hit")
	case cacheReadMiss:
		c.recordCacheEvent(kind, "get", "miss")
	case cacheReadInvalid, cacheReadFailed:
		c.recordCacheEvent(kind, "get", "error")
	}
}

// loadProductFromSource reads the source repository without accessing the cache.
// ErrNotFound becomes an absence entry for negative caching; other errors are
// returned to the caller and are not cached.
func (c *CachedProducts) loadProductFromSource(ctx context.Context, id int64) (productEntry, error) {
	const op = "products.CachedProducts.loadProductFromSource"

	found, err := c.products.Get(ctx, id)
	if errors.Is(err, application.ErrNotFound) {
		return productEntry{Product: product.Product{ID: id}, NotFound: true}, nil
	}
	if err != nil {
		return productEntry{}, fmt.Errorf("%s: load product: %w", op, err)
	}
	return productEntry{Product: found}, nil
}
