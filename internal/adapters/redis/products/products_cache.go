// Package products implements best-effort Redis cache-aside for product and
// statistics reads. Successful source writes trigger cache invalidation.
package products

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/forest-shadow/hm-cached-products/internal/adapters/redis"
	"github.com/forest-shadow/hm-cached-products/internal/application"
	"github.com/forest-shadow/hm-cached-products/internal/product"
)

// CacheClient defines the cache operations used by CachedProducts.
// Values are opaque bytes; CachedProducts handles serialization and deserialization.
// Implementations must apply a timeout to each operation, including when
// the supplied context has no deadline, as during cache invalidation.
type CacheClient interface {
	// Get must return an error matching redis.ErrNotFound when the key is absent.
	Get(context.Context, string) ([]byte, error)
	Set(context.Context, string, []byte, time.Duration) error
	Delete(context.Context, ...string) error
}

type Observer func(kind, operation, result string)

type Config struct {
	Namespace   string
	TTL         time.Duration
	StatsTTL    time.Duration
	LoadTimeout time.Duration
}

func (c Config) Validate() error {
	if _, err := newProductKeys(c.Namespace); err != nil {
		return err
	}
	if c.TTL <= 0 {
		return errors.New("cache TTL must be positive")
	}
	if c.StatsTTL <= 0 {
		return errors.New("stats cache TTL must be positive")
	}
	if c.LoadTimeout < 0 {
		return errors.New("cache load timeout must not be negative")
	}
	return nil
}

// CachedProducts wraps the application ports with cache-aside reads and cache
// invalidation after successful source writes.
type CachedProducts struct {
	products application.ProductRepository
	stats    application.StatsReader
	cache    CacheClient
	config   Config
	observe  Observer
	keys     productKeys
}

var (
	_ application.ProductRepository = (*CachedProducts)(nil)
	_ application.StatsReader       = (*CachedProducts)(nil)
)

func New(
	products application.ProductRepository,
	stats application.StatsReader,
	cache CacheClient,
	config Config,
	observe Observer,
) (*CachedProducts, error) {
	const op = "products.New"
	if products == nil || stats == nil || cache == nil {
		return nil, fmt.Errorf("%s: product repository, stats reader and cache are required", op)
	}
	if err := config.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	keys, err := newProductKeys(config.Namespace)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	if config.LoadTimeout == 0 {
		config.LoadTimeout = 5 * time.Second
	}
	return &CachedProducts{
		products: products,
		stats:    stats,
		cache:    cache,
		config:   config,
		observe:  observe,
		keys:     keys,
	}, nil
}

// Get uses cache-aside: return a valid cached product, otherwise read the
// authoritative value from PostgreSQL and try to cache it for later requests.
// Cache failures must not prevent a successful database read.
func (c *CachedProducts) Get(ctx context.Context, id int64) (product.Product, error) {
	const op = "products.CachedProducts.Get"

	value, err := c.cache.Get(ctx, c.keys.product(id))
	cacheWritable := true

	switch {
	case err == nil:
		var found productEntry
		// Accept a decoded entry only if its ID matches and it is either a product
		// with NotFound=false and Version>0, or an absence marker with
		// NotFound=true and Version=0. Otherwise reload it from the source.
		decoded := json.Unmarshal(value, &found) == nil
		valid := (found.NotFound && found.Version == 0) || (!found.NotFound && found.Version > 0)
		if decoded && found.ID == id && valid {
			c.recordCacheEvent("product", "get", "hit")
			if found.NotFound {
				return product.Product{}, fmt.Errorf("%s: cached absence: %w", op, application.ErrNotFound)
			}
			return found.Product, nil
		}
		c.recordCacheEvent("product", "get", "error")
	case errors.Is(err, redis.ErrNotFound):
		c.recordCacheEvent("product", "get", "miss")
	default:
		// Redis itself failed: still read PostgreSQL, but do not attempt a
		// write to a cache that may be unavailable.
		c.recordCacheEvent("product", "get", "error")
		cacheWritable = false
	}

	// Cancellation is different from a cache failure: do not start a new DB
	// query after the caller has abandoned the request.
	if err := ctx.Err(); err != nil {
		return product.Product{}, err
	}

	loadCtx, cancel := context.WithTimeout(ctx, c.config.LoadTimeout)
	defer cancel()
	found, err := c.products.Get(loadCtx, id)
	if err != nil {
		if cacheWritable && errors.Is(err, application.ErrNotFound) {
			c.fill(ctx, "product", c.keys.product(id), productEntry{Product: product.Product{ID: id}, NotFound: true}, negativeTTL())
		}
		return product.Product{}, fmt.Errorf("%s: load product: %w", op, err)
	}
	if !cacheWritable {
		return found, nil
	}

	c.fill(ctx, "product", c.keys.product(id), found, productTTL(c.config.TTL))
	return found, nil
}

func (c *CachedProducts) Create(ctx context.Context, input product.Input) (product.Product, error) {
	const op = "products.CachedProducts.Create"

	created, err := c.products.Create(ctx, input)
	if err != nil {
		return product.Product{}, fmt.Errorf("%s: create product: %w", op, err)
	}
	c.invalidate(ctx, created.ID)
	return created, nil
}

func (c *CachedProducts) Update(ctx context.Context, id, expectedVersion int64, input product.Input) (product.Product, error) {
	const op = "products.CachedProducts.Update"

	updated, err := c.products.Update(ctx, id, expectedVersion, input)
	if err != nil {
		return product.Product{}, fmt.Errorf("%s: update product: %w", op, err)
	}
	c.invalidate(ctx, id)
	return updated, nil
}

func (c *CachedProducts) Delete(ctx context.Context, id int64) error {
	const op = "products.CachedProducts.Delete"

	if err := c.products.Delete(ctx, id); err != nil {
		return fmt.Errorf("%s: delete product: %w", op, err)
	}
	c.invalidate(ctx, id)
	return nil
}

// invalidate removes every cached representation of a product after a
// successful database write. It is best-effort: a Redis failure is observed
// but cannot roll back the write that already succeeded.
func (c *CachedProducts) invalidate(ctx context.Context, id int64) {
	// Keep context values after a committed write even if the caller disconnects.
	// The Redis client supplies a short timeout for this invalidation attempt.
	if err := c.cache.Delete(context.WithoutCancel(ctx), c.keys.invalidationKeys(id)...); err != nil {
		c.recordCacheEvent("product", "delete", "error")
		c.recordCacheEvent("stats", "delete", "error")
	} else {
		c.recordCacheEvent("product", "delete", "ok")
		c.recordCacheEvent("stats", "delete", "ok")
	}
}

func (c *CachedProducts) recordCacheEvent(kind, operation, result string) {
	if c.observe != nil {
		c.observe(kind, operation, result)
	}
}

// A negative entry shares the product key, so normal write invalidation removes it.
type productEntry struct {
	product.Product
	NotFound bool `json:"not_found,omitempty"`
}

// productTTL spreads expiration by up to ten percent in either direction.
func productTTL(base time.Duration) time.Duration {
	spread := base / 10
	// Keep the upper bound representable for any valid time.Duration.
	if room := time.Duration(1<<63-1) - base; spread > room {
		spread = room
	}
	return base - spread + time.Duration(rand.Int64N(int64(2*spread)+1))
}

func negativeTTL() time.Duration {
	return 15*time.Second + time.Duration(rand.Int64N(int64(15*time.Second)+1))
}

// fill serializes entry as JSON and attempts to store it in Redis under key
// with the given TTL. It reports success or failure through the cache observer;
// JSON serialization and Redis write errors are not returned to the caller.
func (c *CachedProducts) fill(ctx context.Context, kind, key string, entry any, ttl time.Duration) {
	value, err := json.Marshal(entry)
	if err != nil {
		c.recordCacheEvent(kind, "set", "error")
		return
	}
	result := "ok"
	if err := c.cache.Set(ctx, key, value, ttl); err != nil {
		result = "error"
	}
	c.recordCacheEvent(kind, "set", result)
}
