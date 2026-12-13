package products

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/forest-shadow/hm-cached-products/internal/application"
	"github.com/forest-shadow/hm-cached-products/internal/product"
)

// A negative entry shares the product key, so normal write invalidation removes it.
type productEntry struct {
	product.Product
	NotFound bool `json:"not_found,omitempty"`
}

// result returns the stored product or ErrNotFound for an authoritative absence.
// The internal absence marker is not exposed to callers.
func (entry productEntry) result() (product.Product, error) {
	const op = "products.productEntry.result"

	if entry.NotFound {
		return product.Product{}, fmt.Errorf("%s: product absence: %w", op, application.ErrNotFound)
	}
	return entry.Product, nil
}

// decodeProductEntry validates the JSON, product ID, version, and absence marker.
// A positive snapshot must have a positive version; an absence marker must have none.
func decodeProductEntry(value []byte, id int64) (productEntry, bool) {
	var entry productEntry
	if json.Unmarshal(value, &entry) != nil || entry.ID != id {
		return productEntry{}, false
	}
	if entry.NotFound {
		if entry.Version != 0 {
			return productEntry{}, false
		}
	} else if entry.Version <= 0 {
		return productEntry{}, false
	}
	return entry, true
}

// fillProductCache stores a product with ten percent TTL jitter or an absence
// marker for 15–30 seconds. Write failures are observed without hiding source data.
func (c *CachedProducts) fillProductCache(ctx context.Context, id int64, entry productEntry) {
	ttl := c.config.TTL
	if entry.NotFound {
		ttl = negativeTTL()
	} else {
		ttl = productTTL(ttl)
	}
	c.fill(ctx, "product", c.keys.product(id), entry, ttl)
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

// negativeTTL keeps authoritative absence cached for a random 15–30 seconds.
func negativeTTL() time.Duration {
	return 15*time.Second + time.Duration(rand.Int64N(int64(15*time.Second)+1))
}
