package products

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/forest-shadow/hm-cached-products/internal/adapters/redis"
	"github.com/forest-shadow/hm-cached-products/internal/application"
	"github.com/forest-shadow/hm-cached-products/internal/product"
)

type fakeRedis struct {
	readCalls int
	setCalls  int
	mu        sync.Mutex
	items     map[string][]byte
	getErr    error
	setErr    error
	deleteErr error
	lastKey   string
	lastTTL   time.Duration
	deletes   int
	deleted   []string
	deleteCtx context.Context
}

func (c *fakeRedis) Get(_ context.Context, key string) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.readCalls++
	c.lastKey = key
	if c.getErr != nil {
		return nil, c.getErr
	}
	value, ok := c.items[key]
	if !ok {
		return nil, redis.ErrNotFound
	}
	return value, nil
}

func (c *fakeRedis) Set(_ context.Context, key string, value []byte, ttl time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.setCalls++
	c.lastKey, c.lastTTL = key, ttl

	if c.setErr != nil {
		return c.setErr
	}
	c.items[key] = value

	return nil
}

func (c *fakeRedis) Delete(ctx context.Context, keys ...string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.deleteCtx = ctx
	c.deletes++
	c.deleted = append(c.deleted, keys...)

	if c.deleteErr != nil {
		return c.deleteErr
	}
	for _, key := range keys {
		delete(c.items, key)
	}

	return nil
}

type fakeRepo struct {
	item       product.Product
	getCalls   int
	statsCalls int
	getErr     error
	statsErr   error
	writeErr   error
}

func (r *fakeRepo) Get(context.Context, int64) (product.Product, error) {
	r.getCalls++
	if r.getErr != nil {
		return product.Product{}, r.getErr
	}
	return r.item, nil
}

func (r *fakeRepo) Create(context.Context, product.Input) (product.Product, error) {
	if r.writeErr != nil {
		return product.Product{}, r.writeErr
	}
	return r.item, nil
}

func (r *fakeRepo) Update(_ context.Context, _ int64, _ int64, input product.Input) (product.Product, error) {
	if r.writeErr != nil {
		return product.Product{}, r.writeErr
	}
	r.item.Name = input.Name
	r.item.Version++

	return r.item, nil
}

func (r *fakeRepo) Delete(context.Context, int64) error { return r.writeErr }

func (r *fakeRepo) Stats(_ context.Context, id int64, window string, _ *time.Time) (product.Stats, error) {
	r.statsCalls++
	if r.statsErr != nil {
		return product.Stats{}, r.statsErr
	}
	return product.Stats{ProductID: id, Window: window, ViewCount: 42}, nil
}

func TestCachedProductsCacheAsideAndInvalidation(t *testing.T) {
	store := &fakeRepo{item: product.Product{ID: 3, Name: "Tea", Price: 100, Version: 1}}
	redisFake := &fakeRedis{items: map[string][]byte{}}
	results := map[string]int{}

	cachedRepo, err := New(
		store, store, redisFake,
		Config{
			Namespace: "products_test",
			TTL:       30 * time.Second,
			StatsTTL:  15 * time.Second,
		},
		func(kind, op, result string) {
			results[kind+":"+op+":"+result]++
		},
	)

	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	ctx := context.Background()
	t.Run("product miss then hit", func(t *testing.T) {
		for range 2 {
			found, err := cachedRepo.Get(ctx, 3)
			if err != nil {
				t.Fatalf("Get() error = %v", err)
			}
			if found.Name != "Tea" {
				t.Fatalf("Get().Name = %q, want Tea", found.Name)
			}
		}
		if store.getCalls != 1 {
			t.Errorf("database Get calls = %d, want 1", store.getCalls)
		}
		if redisFake.lastKey != "products_test:product:v2:3" || (redisFake.lastTTL < 27*time.Second || redisFake.lastTTL > 33*time.Second) {
			t.Errorf("cache key = %q, TTL = %v; want product v2 key and TTL in [27s, 33s]", redisFake.lastKey, redisFake.lastTTL)
		}
		for _, event := range []string{"product:get:miss", "product:get:hit", "product:set:ok"} {
			if results[event] != 1 {
				t.Errorf("metric %q = %d, want 1", event, results[event])
			}
		}
	})
	t.Run("stats miss then hit", func(t *testing.T) {
		for range 2 {
			stats, err := cachedRepo.Stats(ctx, 3, "24h", nil)
			if err != nil {
				t.Fatalf("Stats() error = %v", err)
			}
			if stats.ViewCount != 42 {
				t.Fatalf("Stats().ViewCount = %d, want 42", stats.ViewCount)
			}
		}
		if store.statsCalls != 1 || redisFake.lastKey != "products_test:product-stats:v1:3:24h" || redisFake.lastTTL != 15*time.Second {
			t.Errorf("stats cache: database calls=%d key=%q TTL=%v", store.statsCalls, redisFake.lastKey, redisFake.lastTTL)
		}
		if results["stats:get:hit"] != 1 {
			t.Errorf("stats hit count = %d, want 1", results["stats:get:hit"])
		}
	})

	t.Run("writes invalidate product and stats keys", func(t *testing.T) {
		updated, err := cachedRepo.Update(ctx, 3, 1, product.Input{Name: "Coffee", Price: 200})
		if err != nil {
			t.Fatalf("Update() error = %v", err)
		}
		if updated.Version != 2 || redisFake.deletes != 1 {
			t.Fatalf("Update(): version=%d, invalidations=%d; want 2 and 1", updated.Version, redisFake.deletes)
		}
		if len(redisFake.deleted) != 6 || redisFake.deleted[0] != "products_test:product:v2:3" || redisFake.deleted[2] != "products_test:product-stats:v1:3:24h" {
			t.Fatalf("Update() invalidated keys = %v, want product and five stats windows", redisFake.deleted)
		}
		found, err := cachedRepo.Get(ctx, 3)
		if err != nil {
			t.Fatalf("Get() after Update() error = %v", err)
		}
		if found.Name != "Coffee" || store.getCalls != 2 {
			t.Fatalf("Get() after Update(): name=%q, database calls=%d; want Coffee and 2", found.Name, store.getCalls)
		}
		if err := cachedRepo.Delete(ctx, 3); err != nil {
			t.Fatalf("Delete() error = %v", err)
		}
		if redisFake.deletes != 2 || len(redisFake.deleted) != 12 || redisFake.deleted[6] != "products_test:product:v2:3" || redisFake.deleted[11] != "products_test:product-stats:v1:3:all" {
			t.Fatalf("Delete() invalidations=%d, keys=%v; want product and every stats window", redisFake.deletes, redisFake.deleted)
		}
	})
}

func TestCachedProductsFailsOpenAndSkipsInvalidationOnFailedWrite(t *testing.T) {
	store := &fakeRepo{item: product.Product{ID: 1, Name: "Tea", Version: 1}}
	redisFake := &fakeRedis{items: map[string][]byte{}, getErr: errors.New("redis unavailable"), setErr: errors.New("redis unavailable"), deleteErr: errors.New("redis unavailable")}
	results := map[string]int{}
	cachedRepo, err := New(store, store, redisFake, Config{Namespace: "products", TTL: time.Second, StatsTTL: time.Second}, func(kind, op, result string) {
		results[kind+":"+op+":"+result]++
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	ctx := context.Background()
	t.Run("Redis read errors fall back to database", func(t *testing.T) {
		if _, err := cachedRepo.Get(ctx, 1); err != nil {
			t.Fatalf("Get() error = %v, want database fallback", err)
		}
		if store.getCalls != 1 || results["product:get:error"] != 1 || results["product:set:error"] != 0 {
			t.Errorf("Get(): database calls=%d, cache events=%v", store.getCalls, results)
		}
		if _, err := cachedRepo.Stats(ctx, 1, "24h", nil); err != nil {
			t.Fatalf("Stats() error = %v, want database fallback", err)
		}
		if store.statsCalls != 1 || results["stats:get:error"] != 1 {
			t.Errorf("Stats(): database calls=%d, cache events=%v", store.statsCalls, results)
		}
	})
	t.Run("failed database writes do not invalidate cache", func(t *testing.T) {
		store.writeErr = application.ErrConflict
		if _, err := cachedRepo.Update(ctx, 1, 1, product.Input{}); !errors.Is(err, application.ErrConflict) {
			t.Errorf("Update() error = %v, want conflict", err)
		}
		if err := cachedRepo.Delete(ctx, 1); !errors.Is(err, application.ErrConflict) {
			t.Errorf("Delete() error = %v, want conflict", err)
		}
		if redisFake.deletes != 0 {
			t.Errorf("cache invalidations = %d, want 0", redisFake.deletes)
		}
	})
	t.Run("successful database write survives Redis delete error", func(t *testing.T) {
		store.writeErr = nil
		if _, err := cachedRepo.Update(ctx, 1, 1, product.Input{Name: "Coffee"}); err != nil {
			t.Fatalf("Update() error = %v, want successful database write", err)
		}
		if redisFake.deletes != 1 || results["product:delete:error"] != 1 || results["stats:delete:error"] != 1 {
			t.Errorf("cache invalidations=%d, cache events=%v; want one failed invalidation", redisFake.deletes, results)
		}
	})
}

func TestCachedProductsReturnsDatabaseValueWhenCacheSetFails(t *testing.T) {
	store := &fakeRepo{item: product.Product{ID: 1, Name: "Tea", Version: 1}}
	redisFake := &fakeRedis{items: map[string][]byte{}, setErr: errors.New("write failed")}
	results := map[string]int{}
	cachedRepo, err := New(store, store, redisFake, Config{Namespace: "products", TTL: time.Second, StatsTTL: time.Second}, func(kind, op, result string) {
		results[kind+":"+op+":"+result]++
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cachedRepo.Get(context.Background(), 1); err != nil {
		t.Fatalf("Get() error = %v, want database product despite cache Set failure", err)
	}
	if results["product:set:error"] != 1 {
		t.Errorf("product cache Set errors = %d, want 1", results["product:set:error"])
	}
	if _, err := cachedRepo.Stats(context.Background(), 1, "all", nil); err != nil {
		t.Fatalf("Stats() error = %v, want database stats despite cache Set failure", err)
	}
	if results["stats:set:error"] != 1 {
		t.Errorf("stats cache Set errors = %d, want 1", results["stats:set:error"])
	}
}

func TestCachedProductsRejectsCorruptOrWrongProductEntry(t *testing.T) {
	store := &fakeRepo{item: product.Product{ID: 2, Name: "Correct", Version: 1}}
	wrong, err := json.Marshal(product.Product{ID: 9, Name: "Wrong", Version: 1})
	if err != nil {
		t.Fatalf("marshal wrong cached product: %v", err)
	}
	redisFake := &fakeRedis{items: map[string][]byte{"products:product:v2:2": wrong}}
	cachedRepo, err := New(store, store, redisFake, Config{Namespace: "products", TTL: time.Second, StatsTTL: time.Second}, nil)
	if err != nil {
		t.Fatal(err)
	}
	found, err := cachedRepo.Get(context.Background(), 2)
	if err != nil {
		t.Fatalf("Get() error = %v, want database fallback", err)
	}
	if found.ID != 2 || store.getCalls != 1 {
		t.Fatalf("Get() = %+v, database calls = %d; want product 2 from database", found, store.getCalls)
	}
}

func TestConfigValidation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		config Config
	}{
		{name: "namespace contains separator", config: Config{Namespace: "a:*", TTL: time.Second, StatsTTL: time.Second}},
		{name: "product TTL is zero", config: Config{Namespace: "a", StatsTTL: time.Second}},
		{name: "stats TTL is zero", config: Config{Namespace: "a", TTL: time.Second}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.config.Validate()
			if err == nil {
				t.Fatalf("Validate(%+v) error = nil, want validation error", tc.config)
			}
			if !strings.HasPrefix(err.Error(), "products.Config.Validate: ") {
				t.Errorf("Validate() error = %q, want operation prefix", err)
			}
		})
	}
}

func TestCachedProductsSourceErrorsRetainIdentityAndOperation(t *testing.T) {
	for _, sourceErr := range []error{application.ErrNotFound, context.Canceled, context.DeadlineExceeded, errors.New("database unavailable")} {
		store := &fakeRepo{getErr: sourceErr, statsErr: sourceErr, writeErr: sourceErr}
		redisFake := &fakeRedis{items: map[string][]byte{}}
		cachedRepo, err := New(store, store, redisFake, Config{Namespace: "products", TTL: time.Second, StatsTTL: time.Second}, nil)
		if err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		for _, tc := range []struct {
			name string
			call func() error
		}{
			{name: "Get", call: func() error { _, err := cachedRepo.Get(ctx, 1); return err }},
			{name: "Stats", call: func() error { _, err := cachedRepo.Stats(ctx, 1, "24h", nil); return err }},
			{name: "Create", call: func() error { _, err := cachedRepo.Create(ctx, product.Input{}); return err }},
			{name: "Update", call: func() error { _, err := cachedRepo.Update(ctx, 1, 1, product.Input{}); return err }},
			{name: "Delete", call: func() error { return cachedRepo.Delete(ctx, 1) }},
		} {
			t.Run(sourceErr.Error()+"/"+tc.name, func(t *testing.T) {
				err := tc.call()
				if !errors.Is(err, sourceErr) {
					t.Fatalf("error = %v, want %v", err, sourceErr)
				}
				if !strings.HasPrefix(err.Error(), "products.CachedProducts."+tc.name+": ") {
					t.Errorf("error = %q, want operation prefix", err)
				}
				if strings.Count(err.Error(), "products.CachedProducts."+tc.name+": ") != 1 {
					t.Errorf("error = %q, want public operation exactly once", err)
				}
			})
		}
		wantEntries := 0
		if errors.Is(sourceErr, application.ErrNotFound) {
			wantEntries = 1 // Only authoritative product absence is negatively cached.
		}
		if len(redisFake.items) != wantEntries || redisFake.deletes != 0 {
			t.Errorf("source failures changed cache: items=%v, deletes=%d", redisFake.items, redisFake.deletes)
		}
	}
}

func TestCachedProductsRejectsInvalidWindowBeforeIO(t *testing.T) {
	store := &fakeRepo{}
	redisFake := &fakeRedis{items: map[string][]byte{}}
	cachedRepo, err := New(store, store, redisFake, Config{Namespace: "products", TTL: time.Second, StatsTTL: time.Second}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cachedRepo.Stats(context.Background(), 1, "invalid", nil); !errors.Is(err, application.ErrInvalidWindow) {
		t.Fatalf("Stats() error = %v, want invalid window", err)
	} else if !strings.HasPrefix(err.Error(), "products.CachedProducts.Stats: ") {
		t.Errorf("Stats() error = %q, want operation prefix", err)
	}
	if redisFake.lastKey != "" || store.statsCalls != 0 {
		t.Errorf("invalid window reached storage: key=%q, source calls=%d", redisFake.lastKey, store.statsCalls)
	}
}

func TestCachedProductsCanceledReadsDoNotReachSource(t *testing.T) {
	store := &fakeRepo{}
	redisFake := &fakeRedis{items: map[string][]byte{}}
	cachedRepo, err := New(store, store, redisFake, Config{Namespace: "products", TTL: time.Second, StatsTTL: time.Second}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := cachedRepo.Get(ctx, 1); !errors.Is(err, context.Canceled) {
		t.Errorf("Get() error = %v, want context.Canceled", err)
	} else if !strings.HasPrefix(err.Error(), "products.CachedProducts.Get: ") {
		t.Errorf("Get() error = %q, want operation prefix", err)
	}
	if _, err := cachedRepo.Stats(ctx, 1, "24h", nil); !errors.Is(err, context.Canceled) {
		t.Errorf("Stats() error = %v, want context.Canceled", err)
	} else if !strings.HasPrefix(err.Error(), "products.CachedProducts.Stats: ") {
		t.Errorf("Stats() error = %q, want operation prefix", err)
	}
	if store.getCalls != 0 || store.statsCalls != 0 {
		t.Errorf("canceled reads reached source: product calls=%d, stats calls=%d", store.getCalls, store.statsCalls)
	}
}

// Simulate a successful commit followed by a client disconnect before return.
type cancelAfterCommitRepo struct {
	*fakeRepo
	cancel context.CancelFunc
}

func (r *cancelAfterCommitRepo) Update(ctx context.Context, id, version int64, input product.Input) (product.Product, error) {
	updated, err := r.fakeRepo.Update(ctx, id, version, input)
	r.cancel()
	return updated, err
}

func TestCachedProductsInvalidatesAfterCommittedWriteDespiteCancellation(t *testing.T) {
	type contextKey struct{}
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), contextKey{}, "request"))
	defer cancel()
	store := &cancelAfterCommitRepo{fakeRepo: &fakeRepo{item: product.Product{ID: 3, Version: 1}}, cancel: cancel}
	redisFake := &fakeRedis{items: map[string][]byte{}}
	cachedRepo, err := New(store, store, redisFake, Config{Namespace: "products", TTL: time.Second, StatsTTL: time.Second}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cachedRepo.Update(ctx, 3, 1, product.Input{Name: "Coffee"}); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() != context.Canceled || redisFake.deletes != 1 {
		t.Fatalf("caller cancellation = %v, invalidations = %d; want canceled caller and one invalidation", ctx.Err(), redisFake.deletes)
	}
	if redisFake.deleteCtx.Err() != nil || redisFake.deleteCtx.Value(contextKey{}) != "request" {
		t.Errorf("invalidation context: error=%v, request=%v", redisFake.deleteCtx.Err(), redisFake.deleteCtx.Value(contextKey{}))
	}
}

func TestCachedProductsCreateInvalidatesEveryEntry(t *testing.T) {
	store := &fakeRepo{item: product.Product{ID: 3, Name: "Tea", Version: 1}}
	redisFake := &fakeRedis{items: map[string][]byte{}}
	cachedRepo, err := New(store, store, redisFake, Config{Namespace: "products", TTL: time.Second, StatsTTL: time.Second}, nil)
	if err != nil {
		t.Fatal(err)
	}
	keys := cachedRepo.keys.invalidationKeys(3)
	for _, key := range keys {
		redisFake.items[key] = []byte("old cached value")
	}
	created, err := cachedRepo.Create(context.Background(), product.Input{Name: "Tea"})
	if err != nil || created != store.item {
		t.Fatalf("Create() = (%+v, %v), want source product", created, err)
	}
	if !reflect.DeepEqual(redisFake.deleted, keys) || len(redisFake.items) != 0 {
		t.Errorf("deleted=%v, remaining=%v; want all cache entries removed", redisFake.deleted, redisFake.items)
	}
}

func TestCachedProductsRepairsMalformedEntries(t *testing.T) {
	store := &fakeRepo{item: product.Product{ID: 3, Name: "Tea", Version: 1}}
	redisFake := &fakeRedis{items: map[string][]byte{
		"products:product:v2:3":          []byte("{broken"),
		"products:product-stats:v1:3:7d": []byte("{broken"),
	}}
	cachedRepo, err := New(store, store, redisFake, Config{Namespace: "products", TTL: time.Second, StatsTTL: time.Second}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := cachedRepo.Get(context.Background(), 3); err != nil {
			t.Fatal(err)
		}
		if _, err := cachedRepo.Stats(context.Background(), 3, "7d", nil); err != nil {
			t.Fatal(err)
		}
	}
	if store.getCalls != 1 || store.statsCalls != 1 {
		t.Errorf("source reads: product=%d, stats=%d; want one each after repair", store.getCalls, store.statsCalls)
	}
	for key, value := range redisFake.items {
		if !json.Valid(value) {
			t.Errorf("key %q contains malformed cached value %q", key, value)
		}
	}
}

func ruleFixture(t *testing.T, reader application.StatsReader, cfg Config) (*CachedProducts, *fakeRedis, *fakeRepo) {
	t.Helper()
	store := &fakeRepo{item: product.Product{ID: 3, Name: "Tea", Version: 1}}
	if reader == nil {
		reader = store
	}
	cache := &fakeRedis{items: make(map[string][]byte)}
	cfg.Namespace, cfg.TTL, cfg.StatsTTL = "rules", 5*time.Minute, 30*time.Second
	c, err := New(store, reader, cache, cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c, cache, store
}

func TestProductCacheRules(t *testing.T) {
	t.Run("five minute TTL is spread between four and a half and five and a half minutes", func(t *testing.T) {
		c, cache, _ := ruleFixture(t, nil, Config{})
		ttls := make(map[time.Duration]bool)
		for range 32 {
			if _, err := c.Get(t.Context(), 3); err != nil {
				t.Fatal(err)
			}
			if cache.lastTTL < 270*time.Second || cache.lastTTL > 330*time.Second {
				t.Fatalf("product TTL = %v, want [270s,330s]", cache.lastTTL)
			}
			ttls[cache.lastTTL] = true
			if err := cache.Delete(t.Context(), c.keys.product(3)); err != nil {
				t.Fatal(err)
			}
		}
		if len(ttls) < 2 {
			t.Fatal("product fills all used the same expiration")
		}
	})
	t.Run("authoritative absence is cached for fifteen to thirty seconds and invalidated by create", func(t *testing.T) {
		c, cache, store := ruleFixture(t, nil, Config{})
		store.getErr = fmt.Errorf("source: %w", application.ErrNotFound)
		for range 2 {
			if _, err := c.Get(t.Context(), 3); !errors.Is(err, application.ErrNotFound) {
				t.Fatalf("Get() error = %v, want not found", err)
			} else if !strings.HasPrefix(err.Error(), "products.CachedProducts.Get: ") {
				t.Errorf("Get() error = %q, want operation prefix on miss and hit", err)
			}
		}
		if store.getCalls != 1 || cache.lastTTL < 15*time.Second || cache.lastTTL > 30*time.Second {
			t.Fatalf("negative cache: source reads=%d, TTL=%v", store.getCalls, cache.lastTTL)
		}
		store.getErr = nil
		if _, err := c.Create(t.Context(), product.Input{Name: "Tea"}); err != nil {
			t.Fatal(err)
		}
		if found, err := c.Get(t.Context(), 3); err != nil || found.ID != 3 || store.getCalls != 2 {
			t.Fatalf("Get after create = (%+v,%v), reads=%d", found, err, store.getCalls)
		}
	})
	t.Run("transient errors and failed negative fills preserve the source error", func(t *testing.T) {
		for _, sourceErr := range []error{context.DeadlineExceeded, application.ErrNotFound} {
			c, cache, store := ruleFixture(t, nil, Config{})
			store.getErr = sourceErr
			cache.setErr = errors.New("Redis unavailable")
			for range 2 {
				if _, err := c.Get(t.Context(), 3); !errors.Is(err, sourceErr) {
					t.Fatalf("Get error = %v, want %v", err, sourceErr)
				}
			}
			if store.getCalls != 2 || len(cache.items) != 0 {
				t.Fatalf("failed fills/errors cached: reads=%d, entries=%d", store.getCalls, len(cache.items))
			}
		}
	})
	t.Run("a negative marker for another product cannot cause a false not found", func(t *testing.T) {
		c, cache, _ := ruleFixture(t, nil, Config{})
		value, _ := json.Marshal(productEntry{Product: product.Product{ID: 9}, NotFound: true})
		cache.items[c.keys.product(3)] = value
		if found, err := c.Get(t.Context(), 3); err != nil || found.ID != 3 {
			t.Fatalf("Get = (%+v,%v), want source product 3", found, err)
		}
	})
	t.Run("a positive product mixed with a negative marker is corrupt", func(t *testing.T) {
		c, cache, store := ruleFixture(t, nil, Config{})
		value, _ := json.Marshal(productEntry{Product: store.item, NotFound: true})
		cache.items[c.keys.product(3)] = value
		if found, err := c.Get(t.Context(), 3); err != nil || found.ID != 3 || store.getCalls != 1 {
			t.Fatalf("Get = (%+v,%v), reads=%d; want source product", found, err, store.getCalls)
		}
	})
}

type blockedProductSource struct{ *fakeRepo }

func (r blockedProductSource) Get(ctx context.Context, _ int64) (product.Product, error) {
	<-ctx.Done()
	return product.Product{}, ctx.Err()
}

func TestProductSourceFallbackIsBounded(t *testing.T) {
	store := blockedProductSource{&fakeRepo{}}
	cache := &fakeRedis{items: make(map[string][]byte), getErr: errors.New("Redis unavailable")}
	c, err := New(store, store, cache, Config{Namespace: "bounded", TTL: 5 * time.Minute, StatsTTL: 30 * time.Second, LoadTimeout: time.Millisecond}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(t.Context(), 3); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Get error=%v, want bounded source timeout", err)
	}
	if len(cache.items) != 0 {
		t.Fatal("a source timeout was negatively cached")
	}
}

func (c *fakeRedis) reads() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.readCalls
}

func (c *fakeRedis) writes() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.setCalls
}
