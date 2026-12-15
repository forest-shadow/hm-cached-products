package products

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/forest-shadow/hm-cached-products/internal/application"
	"github.com/forest-shadow/hm-cached-products/internal/product"
)

type fakeLease struct {
	token   string
	expires time.Time
}

// Three Cache instances share this fake just as three API processes share Redis.
type distributedCache struct {
	*fakeRedis
	mu             sync.Mutex
	leases         map[string]fakeLease
	acquireErr     error
	releaseErr     error
	releaseContext error
}

func (c *distributedCache) TryAcquire(ctx context.Context, key, token string, ttl time.Duration) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.acquireErr != nil {
		return false, c.acquireErr
	}
	if lease, ok := c.leases[key]; ok && time.Now().Before(lease.expires) {
		return false, nil
	}
	c.leases[key] = fakeLease{token: token, expires: time.Now().Add(ttl)}
	return true, nil
}

func (c *distributedCache) Release(ctx context.Context, key, token string) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.releaseContext = ctx.Err()
	if c.releaseErr != nil {
		return false, c.releaseErr
	}
	lease, ok := c.leases[key]
	if !ok || time.Now().After(lease.expires) || lease.token != token {
		return false, nil
	}
	delete(c.leases, key)
	return true, nil
}

func newDistributedCache(t *testing.T, store *concurrentStore, shared *distributedCache, observe Observer) *CachedProducts {
	t.Helper()
	repo, err := New(store, store, shared, Config{
		Namespace: "distributed", TTL: time.Minute, StatsTTL: time.Minute,
		Singleflight: SingleflightConfig{Enabled: true, LoadTimeout: 500 * time.Millisecond},
		DistributedLock: DistributedLockConfig{
			Enabled: true, LeaseTTL: time.Second, WaitTimeout: 200 * time.Millisecond,
			PollInterval: 2 * time.Millisecond, ReleaseTimeout: 50 * time.Millisecond,
		},
	}, observe)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return repo
}

func TestDistributedLockCombinesThreeIndependentCaches(t *testing.T) {
	for _, tc := range []struct {
		name string
		read func(context.Context, *CachedProducts) error
	}{
		{"product", func(ctx context.Context, repo *CachedProducts) error {
			found, err := repo.Get(ctx, 3)
			if err == nil && found.ID != 3 {
				return fmt.Errorf("product ID = %d, want 3", found.ID)
			}
			return err
		}},
		{"stats", func(ctx context.Context, repo *CachedProducts) error {
			found, err := repo.Stats(ctx, 3, "24h", nil)
			if err == nil && (found.ProductID != 3 || found.Window != "24h") {
				return fmt.Errorf("stats = %+v, want product 3 and 24h", found)
			}
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			shared := &distributedCache{fakeRedis: &fakeRedis{items: map[string][]byte{}}, leases: map[string]fakeLease{}}
			store := &concurrentStore{getCalls: map[int64]int{}, statsCalls: map[string]int{}}
			release := make(chan struct{})
			releaseLoad := sync.OnceFunc(func() { close(release) })
			defer releaseLoad()
			contendedEvents := make(chan struct{}, 3)
			store.onGet = func(ctx context.Context, _ int64) error {
				select {
				case <-release:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			store.onStats = func(ctx context.Context, _ int64, _ string) error { return store.onGet(ctx, 3) }
			var acquired, contended, fallback atomic.Int64
			observe := func(_ string, operation, result string) {
				if operation != "lock" {
					return
				}
				switch result {
				case "acquired":
					acquired.Add(1)
				case "contended":
					contended.Add(1)
					contendedEvents <- struct{}{}
				case "fallback":
					fallback.Add(1)
				}
			}
			repos := []*CachedProducts{
				newDistributedCache(t, store, shared, observe),
				newDistributedCache(t, store, shared, observe),
				newDistributedCache(t, store, shared, observe),
			}
			for _, repo := range repos {
				repo.config.Singleflight.LoadTimeout = 5 * time.Second
				repo.config.DistributedLock.LeaseTTL = 6 * time.Second
				repo.config.DistributedLock.WaitTimeout = 2 * time.Second
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			start := make(chan struct{})
			results := make(chan error, 100)
			waiters := make([]*waitingContext, 100)
			for i := range 100 {
				repo := repos[i%3]
				waiter := &waitingContext{Context: ctx, waiting: make(chan struct{})}
				waiters[i] = waiter
				go func() { <-start; results <- tc.read(waiter, repo) }()
			}
			close(start)
			for _, waiter := range waiters {
				waitForSignal(t, waiter.waiting, "joining local flight")
			}
			for range 2 {
				waitForSignal(t, contendedEvents, "other API contending for lease")
			}
			releaseLoad()
			for range 100 {
				if err := <-results; err != nil {
					t.Fatalf("read failed: %v", err)
				}
			}
			products, stats := store.reads()
			t.Logf("instances=3 callers=100 kind=%s source_loads=%d", tc.name, products+stats)
			if tc.name == "product" && (products != 1 || stats != 0) || tc.name == "stats" && (products != 0 || stats != 1) {
				t.Fatalf("database reads product=%d stats=%d, want one read of %s", products, stats, tc.name)
			}
			if acquired.Load() != 1 || contended.Load() == 0 || fallback.Load() != 0 {
				t.Errorf("lock events acquired=%d contended=%d fallback=%d, want 1, positive, 0", acquired.Load(), contended.Load(), fallback.Load())
			}
		})
	}
}

func TestDistributedLockFallsBackWhenOwnerDoesNotFillCache(t *testing.T) {
	shared := &distributedCache{fakeRedis: &fakeRedis{items: map[string][]byte{}}, leases: map[string]fakeLease{}}
	store := &concurrentStore{getCalls: map[int64]int{}, statsCalls: map[string]int{}}
	var fallbacks atomic.Int64
	repo := newDistributedCache(t, store, shared, func(_ string, op, result string) {
		if op == "lock" && result == "fallback" {
			fallbacks.Add(1)
		}
	})
	key := repo.keys.product(3) + ":lock"
	shared.leases[key] = fakeLease{token: "crashed owner", expires: time.Now().Add(time.Second)}
	start := time.Now()
	if _, err := repo.Get(context.Background(), 3); err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if elapsed := time.Since(start); elapsed < 150*time.Millisecond || elapsed > time.Second {
		t.Errorf("wait time = %v, want bounded wait near 200ms", elapsed)
	}
	reads, _ := store.reads()
	if reads != 1 || fallbacks.Load() != 1 || shared.writes() != 0 {
		t.Errorf("database reads=%d fallbacks=%d cache writes=%d, want 1, 1, 0", reads, fallbacks.Load(), shared.writes())
	}
}

func TestDistributedLockRedisFailureUsesDatabase(t *testing.T) {
	shared := &distributedCache{
		fakeRedis: &fakeRedis{items: map[string][]byte{}},
		leases:    map[string]fakeLease{}, acquireErr: errors.New("Redis unavailable"),
	}
	store := &concurrentStore{getCalls: map[int64]int{}, statsCalls: map[string]int{}}
	var fallbacks atomic.Int64
	repo := newDistributedCache(t, store, shared, func(_ string, op, result string) {
		if op == "lock" && result == "fallback" {
			fallbacks.Add(1)
		}
	})
	if _, err := repo.Get(context.Background(), 3); err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	reads, _ := store.reads()
	if reads != 1 || fallbacks.Load() != 1 || shared.writes() != 0 {
		t.Errorf("database reads=%d fallbacks=%d cache writes=%d, want 1, 1, 0", reads, fallbacks.Load(), shared.writes())
	}
}

func TestDistributedLockReleaseGetsIndependentDeadline(t *testing.T) {
	shared := &distributedCache{fakeRedis: &fakeRedis{items: map[string][]byte{}}, leases: map[string]fakeLease{}}
	store := &concurrentStore{getCalls: map[int64]int{}, statsCalls: map[string]int{}}
	repo := newDistributedCache(t, store, shared, nil)
	ctx, cancel := context.WithCancel(context.Background())
	_, err := loadWithDistributedLock(repo, ctx, "key", "product", fillAllowed,
		func(context.Context) (product.Product, cacheReadStatus) { return product.Product{}, cacheReadMiss },
		func(context.Context, fillPolicy) (product.Product, error) {
			cancel()
			return product.Product{ID: 3}, nil
		},
	)
	if err != nil {
		t.Fatalf("loadWithDistributedLock() error = %v", err)
	}
	if shared.releaseContext != nil {
		t.Errorf("release context = %v, want independent non-cancelled context", shared.releaseContext)
	}
}

func TestDistributedLockRejectsMissingLockClient(t *testing.T) {
	store := &fakeRepo{}
	_, err := New(store, store, &fakeRedis{items: map[string][]byte{}}, Config{
		Namespace: "products", TTL: time.Second, StatsTTL: time.Second,
		Singleflight:    SingleflightConfig{Enabled: true, LoadTimeout: time.Second},
		DistributedLock: DistributedLockConfig{Enabled: true, LeaseTTL: 2 * time.Second, WaitTimeout: 100 * time.Millisecond, PollInterval: 10 * time.Millisecond, ReleaseTimeout: time.Second},
	}, nil)
	if err == nil {
		t.Fatal("New() error = nil, want lock-capable cache client requirement")
	}
}

var _ application.ProductRepository = (*concurrentStore)(nil)

func TestDistributedLockPreservesLookupFailureAndRepair(t *testing.T) {
	for _, kind := range []string{"product", "stats"} {
		for _, broken := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/RedisFailure=%t", kind, broken), func(t *testing.T) {
				shared := &distributedCache{fakeRedis: &fakeRedis{items: map[string][]byte{}}, leases: map[string]fakeLease{}}
				store := &concurrentStore{getCalls: map[int64]int{}, statsCalls: map[string]int{}}
				var acquired, fallback atomic.Int64
				repo := newDistributedCache(t, store, shared, func(_ string, op, result string) {
					if op == "lock" && result == "acquired" {
						acquired.Add(1)
					}
					if op == "lock" && result == "fallback" {
						fallback.Add(1)
					}
				})
				if broken {
					shared.getErr = errors.New("Redis unavailable")
				} else {
					key := repo.keys.product(3)
					if kind == "stats" {
						key = repo.keys.stats(3, "24h")
					}
					shared.items[key] = []byte("{bad json")
				}
				var err error
				if kind == "product" {
					_, err = repo.Get(t.Context(), 3)
				} else {
					_, err = repo.Stats(t.Context(), 3, "24h", nil)
				}
				if err != nil {
					t.Fatal(err)
				}
				products, stats := store.reads()
				if products+stats != 1 {
					t.Fatalf("source loads = %d, want 1", products+stats)
				}
				if broken {
					if shared.writes() != 0 || acquired.Load() != 0 || fallback.Load() != 1 {
						t.Fatal("failed Redis lookup acquired a lease or filled the cache")
					}
				} else if shared.writes() != 1 || acquired.Load() != 1 || fallback.Load() != 0 {
					t.Fatal("corrupt snapshot was not repaired under its lease")
				}
			})
		}
	}
}

func TestDistributedLockOwnerRechecksCacheAndReleasesOnFailure(t *testing.T) {
	for _, scenario := range []string{"cache filled before acquisition", "recheck failed", "source failed", "release failed"} {
		t.Run(scenario, func(t *testing.T) {
			shared := &distributedCache{fakeRedis: &fakeRedis{items: map[string][]byte{}}, leases: map[string]fakeLease{}}
			store := &concurrentStore{getCalls: map[int64]int{}, statsCalls: map[string]int{}}
			var releaseErrors atomic.Int64
			repo := newDistributedCache(t, store, shared, func(_ string, op, result string) {
				if op == "lock" && result == "release_error" {
					releaseErrors.Add(1)
				}
			})
			problem := errors.New("test failure")
			if scenario == "release failed" {
				shared.releaseErr = problem
			}
			loads := 0
			found, err := loadWithDistributedLock(repo, t.Context(), "product-key", "product", fillAllowed,
				func(context.Context) (product.Product, cacheReadStatus) {
					if scenario == "recheck failed" {
						return product.Product{}, cacheReadFailed
					}
					if scenario == "cache filled before acquisition" {
						return product.Product{ID: 3}, cacheReadHit
					}
					return product.Product{}, cacheReadMiss
				}, func(_ context.Context, policy fillPolicy) (product.Product, error) {
					loads++
					wantPolicy := fillAllowed
					if scenario == "recheck failed" {
						wantPolicy = fillForbidden
					}
					if policy != wantPolicy {
						t.Error("incorrect cache write permission")
					}
					if scenario == "source failed" {
						return product.Product{}, problem
					}
					return product.Product{ID: 3}, nil
				})
			if scenario == "source failed" {
				if !errors.Is(err, problem) {
					t.Fatalf("source error = %v", err)
				}
			} else if err != nil || found.ID != 3 {
				t.Fatalf("result = %+v, %v", found, err)
			}
			wantLoads := 1
			if scenario == "cache filled before acquisition" {
				wantLoads = 0
			}
			if loads != wantLoads {
				t.Fatalf("source loads = %d, want %d", loads, wantLoads)
			}
			if scenario == "release failed" {
				if releaseErrors.Load() != 1 {
					t.Fatal("lease release failure was not observed")
				}
			} else if len(shared.leases) != 0 {
				t.Fatal("lease retained after load completed")
			}
		})
	}
}

func TestDistributedLockCancelledContenderDoesNotLoadSource(t *testing.T) {
	shared := &distributedCache{fakeRedis: &fakeRedis{items: map[string][]byte{}}, leases: map[string]fakeLease{}}
	store := &concurrentStore{getCalls: map[int64]int{}, statsCalls: map[string]int{}}
	repo := newDistributedCache(t, store, shared, nil)
	shared.leases["product-key:lock"] = fakeLease{token: "owner", expires: time.Now().Add(time.Second)}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, err := loadWithDistributedLock(repo, ctx, "product-key", "product", fillAllowed,
		func(context.Context) (product.Product, cacheReadStatus) {
			cancel()
			return product.Product{}, cacheReadMiss
		},
		func(context.Context, fillPolicy) (product.Product, error) {
			t.Error("cancelled contender loaded source")
			return product.Product{}, nil
		})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want cancellation", err)
	}
}

func TestDistributedLockContenderOutcomes(t *testing.T) {
	for _, scenario := range []string{"cache filled", "Redis error", "wait deadline during lookup", "shared cancellation"} {
		t.Run(scenario, func(t *testing.T) {
			shared := &distributedCache{fakeRedis: &fakeRedis{items: map[string][]byte{}}, leases: map[string]fakeLease{}}
			store := &concurrentStore{getCalls: map[int64]int{}, statsCalls: map[string]int{}}
			events := map[string]int{}
			repo := newDistributedCache(t, store, shared, func(_ string, op, result string) {
				if op == "lock" {
					events[result]++
				}
			})
			if scenario == "wait deadline during lookup" {
				repo.config.DistributedLock.WaitTimeout = 5 * time.Millisecond
			}
			shared.leases["shared-key:lock"] = fakeLease{token: "other owner", expires: time.Now().Add(time.Second)}
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			lookups, loads := 0, 0
			found, err := loadWithDistributedLock(repo, ctx, "shared-key", "product", fillAllowed,
				func(lookupCtx context.Context) (product.Product, cacheReadStatus) {
					lookups++
					switch scenario {
					case "Redis error":
						return product.Product{}, cacheReadFailed
					case "wait deadline during lookup":
						<-lookupCtx.Done()
						return product.Product{}, cacheReadFailed
					case "shared cancellation":
						cancel()
						return product.Product{ID: 3}, cacheReadHit
					default:
						// Corrupt data and misses should keep waiting for the owner.
						if lookups == 1 {
							return product.Product{}, cacheReadInvalid
						}
						if lookups == 2 {
							return product.Product{}, cacheReadMiss
						}
						return product.Product{ID: 3}, cacheReadHit
					}
				}, func(_ context.Context, policy fillPolicy) (product.Product, error) {
					loads++
					if policy != fillForbidden {
						t.Error("contender was allowed to fill cache")
					}
					return product.Product{ID: 3}, nil
				})
			wantLoads, wantErrors := 0, 0
			switch scenario {
			case "Redis error":
				wantLoads, wantErrors = 1, 1
			case "wait deadline during lookup":
				wantLoads = 1
			}
			if scenario == "shared cancellation" {
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("error = %v, want cancellation", err)
				}
			} else if err != nil || found.ID != 3 {
				t.Fatalf("result = %+v, %v", found, err)
			}
			if loads != wantLoads || events["fallback"] != wantLoads || events["error"] != wantErrors || events["contended"] != 1 {
				t.Fatalf("source loads=%d events=%v; want loads/fallback=%d errors=%d and one contention", loads, events, wantLoads, wantErrors)
			}
		})
	}
}
