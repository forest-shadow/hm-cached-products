// Package products implements best-effort Redis cache-aside for product and
// statistics reads. Successful source writes trigger cache invalidation.
package products

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"golang.org/x/sync/singleflight"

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

// LockClient coordinates fills across independent caches with token-owned leases.
type LockClient interface {
	TryAcquire(context.Context, string, string, time.Duration) (bool, error)
	Release(context.Context, string, string) (bool, error)
}

type DistributedLockConfig struct {
	Enabled        bool
	LeaseTTL       time.Duration
	WaitTimeout    time.Duration
	PollInterval   time.Duration
	ReleaseTimeout time.Duration
}

type SingleflightConfig struct {
	Enabled     bool
	LoadTimeout time.Duration
}

type Observer func(kind, operation, result string)

type Config struct {
	Namespace       string
	TTL             time.Duration
	StatsTTL        time.Duration
	LoadTimeout     time.Duration // Bounds direct loads when singleflight is disabled.
	Singleflight    SingleflightConfig
	DistributedLock DistributedLockConfig
}

func (c Config) Validate() error {
	const op = "products.Config.Validate"

	if _, err := newProductKeys(c.Namespace); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	if c.TTL <= 0 {
		return fmt.Errorf("%s: cache TTL must be positive", op)
	}
	if c.StatsTTL <= 0 {
		return fmt.Errorf("%s: stats cache TTL must be positive", op)
	}
	if c.LoadTimeout < 0 {
		return fmt.Errorf("%s: cache load timeout must not be negative", op)
	}
	if c.Singleflight.Enabled && c.Singleflight.LoadTimeout <= 0 {
		return fmt.Errorf("%s: singleflight load timeout must be positive when enabled", op)
	}
	if c.DistributedLock.Enabled {
		switch {
		case !c.Singleflight.Enabled:
			return fmt.Errorf("%s: distributed lock requires local singleflight", op)
		case c.DistributedLock.LeaseTTL <= c.Singleflight.LoadTimeout:
			return fmt.Errorf("%s: distributed lock lease must exceed shared load timeout", op)
		case c.DistributedLock.WaitTimeout <= 0 || c.DistributedLock.WaitTimeout >= c.Singleflight.LoadTimeout:
			return fmt.Errorf("%s: distributed lock wait timeout must be positive and shorter than shared load timeout", op)
		case c.DistributedLock.PollInterval <= 0 || c.DistributedLock.PollInterval > c.DistributedLock.WaitTimeout:
			return fmt.Errorf("%s: distributed lock poll interval must be positive and no longer than wait timeout", op)
		case c.DistributedLock.ReleaseTimeout <= 0:
			return fmt.Errorf("%s: distributed lock release timeout must be positive", op)
		}
	}
	return nil
}

// CachedProducts wraps the application ports with cache-aside reads and cache
// invalidation after successful source writes.
type CachedProducts struct {
	products application.ProductRepository
	stats    application.StatsReader
	cache    CacheClient
	lock     LockClient
	loads    singleflight.Group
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
	var lock LockClient
	if config.DistributedLock.Enabled {
		var ok bool
		lock, ok = cache.(LockClient)
		if !ok {
			return nil, fmt.Errorf("%s: distributed lock requires a lock-capable cache client", op)
		}
	}

	return &CachedProducts{
		products: products,
		stats:    stats,
		cache:    cache,
		lock:     lock,
		config:   config,
		observe:  observe,
		keys:     keys,
	}, nil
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
