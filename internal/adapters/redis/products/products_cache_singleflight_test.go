package products

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/forest-shadow/hm-cached-products/internal/adapters/redis"
	"github.com/forest-shadow/hm-cached-products/internal/application"
	"github.com/forest-shadow/hm-cached-products/internal/product"
)

type concurrentStore struct {
	mu         sync.Mutex
	getCalls   map[int64]int
	statsCalls map[string]int
	onGet      func(context.Context, int64) error
	onStats    func(context.Context, int64, string) error
}

func (s *concurrentStore) Get(ctx context.Context, id int64) (product.Product, error) {
	s.mu.Lock()
	s.getCalls[id]++
	s.mu.Unlock()
	if s.onGet != nil {
		if err := s.onGet(ctx, id); err != nil {
			return product.Product{}, err
		}
	}
	return product.Product{ID: id, Name: "Tea", Version: 1}, nil
}

func (s *concurrentStore) Stats(ctx context.Context, id int64, window string, _ *time.Time) (product.Stats, error) {
	s.mu.Lock()
	s.statsCalls[fmt.Sprintf("%d:%s", id, window)]++
	s.mu.Unlock()
	if s.onStats != nil {
		if err := s.onStats(ctx, id, window); err != nil {
			return product.Stats{}, err
		}
	}
	return product.Stats{ProductID: id, Window: window, ViewCount: 42}, nil
}

func (s *concurrentStore) Create(context.Context, product.Input) (product.Product, error) {
	return product.Product{}, errors.New("unused in read test")
}

func (s *concurrentStore) Update(context.Context, int64, int64, product.Input) (product.Product, error) {
	return product.Product{}, errors.New("unused in read test")
}

func (s *concurrentStore) Delete(context.Context, int64) error {
	return errors.New("unused in read test")
}

func (s *concurrentStore) reads() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getCalls[3], s.statsCalls["3:24h"]
}

func newConcurrentProductCache(t *testing.T, store *concurrentStore, cache CacheClient, observe Observer) *CachedProducts {
	t.Helper()
	repo, err := New(store, store, cache, Config{
		Namespace: "singleflight", TTL: time.Minute, StatsTTL: time.Minute,
		Singleflight: SingleflightConfig{Enabled: true, LoadTimeout: 5 * time.Second},
	}, observe)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return repo
}

func TestCacheCombinesConcurrentMisses(t *testing.T) {
	const callers = 100
	for _, tc := range []struct {
		name      string
		kind      string
		read      func(context.Context, *CachedProducts) error
		block     func(*concurrentStore, chan<- struct{}, <-chan struct{})
		getCalls  int
		statCalls int
	}{
		{
			name: "product", kind: "product", getCalls: 1,
			block: func(store *concurrentStore, entered chan<- struct{}, release <-chan struct{}) {
				store.onGet = func(ctx context.Context, _ int64) error {
					select {
					case entered <- struct{}{}:
					default:
					}
					select {
					case <-release:
						return nil
					case <-ctx.Done():
						return ctx.Err()
					}
				}
			},
			read: func(ctx context.Context, repo *CachedProducts) error {
				found, err := repo.Get(ctx, 3)
				if err == nil && (found.ID != 3 || found.Version != 1) {
					return fmt.Errorf("Get() = %+v, want product 3 version 1", found)
				}
				return err
			},
		},
		{
			name: "stats", kind: "stats", statCalls: 1,
			block: func(store *concurrentStore, entered chan<- struct{}, release <-chan struct{}) {
				store.onStats = func(ctx context.Context, _ int64, _ string) error {
					select {
					case entered <- struct{}{}:
					default:
					}
					select {
					case <-release:
						return nil
					case <-ctx.Done():
						return ctx.Err()
					}
				}
			},
			read: func(ctx context.Context, repo *CachedProducts) error {
				found, err := repo.Stats(ctx, 3, "24h", nil)
				if err == nil && (found.ProductID != 3 || found.Window != "24h" || found.ViewCount != 42) {
					return fmt.Errorf("Stats() = %+v, want stats for product 3 and 24h", found)
				}
				return err
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			cache := &fakeRedis{items: map[string][]byte{}}
			store := &concurrentStore{getCalls: map[int64]int{}, statsCalls: map[string]int{}}
			entered := make(chan struct{}, 1)
			release := make(chan struct{})
			tc.block(store, entered, release)
			var misses atomic.Int64
			var fills atomic.Int64
			repo := newConcurrentProductCache(t, store, cache, func(kind, op, result string) {
				if kind == tc.kind && op == "get" && result == "miss" {
					misses.Add(1)
				}
				if kind == tc.kind && op == "set" && result == "ok" {
					fills.Add(1)
				}
			})

			results := make(chan error, callers)
			start := make(chan struct{})
			waiters := make([]*waitingContext, 0, callers)
			for range callers {
				waiter := &waitingContext{Context: ctx, waiting: make(chan struct{})}
				waiters = append(waiters, waiter)
				go func() {
					<-start
					results <- tc.read(waiter, repo)
				}()
			}
			close(start)
			select {
			case <-entered:
			case <-ctx.Done():
				t.Fatal("leader did not enter the database loader")
			}
			for _, waiter := range waiters {
				waitForSignal(t, waiter.waiting, "caller joining the shared load")
			}
			close(release)
			for range callers {
				err := waitForError(t, results, "concurrent read")
				if err != nil {
					t.Errorf("read after concurrent miss: %v", err)
				}
			}
			getCalls, statCalls := store.reads()
			if getCalls != tc.getCalls || statCalls != tc.statCalls {
				t.Errorf("PostgreSQL loads: product=%d stats=%d; want product=%d stats=%d", getCalls, statCalls, tc.getCalls, tc.statCalls)
			}
			if got := cache.writes(); got != 1 {
				t.Errorf("cache fills = %d, want 1", got)
			}
			if got := misses.Load(); got != callers {
				t.Errorf("client miss events = %d, want %d", got, callers)
			}
			if got := fills.Load(); got != 1 {
				t.Errorf("cache set events = %d, want 1", got)
			}

		})
	}
}

// delayedMissCache returns a miss captured before another instance fills Redis.
// The first reader resumes only after the test has written the new value.
type delayedMissCache struct {
	fakeRedis
	firstRead    chan struct{}
	releaseFirst chan struct{}
	once         sync.Once
	reads        atomic.Int32
}

func (c *delayedMissCache) Get(ctx context.Context, key string) ([]byte, error) {
	c.reads.Add(1)
	first := false
	c.once.Do(func() {
		first = true
		close(c.firstRead)
	})
	if first {
		select {
		case <-c.releaseFirst:
			return nil, redis.ErrNotFound
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return c.fakeRedis.Get(ctx, key)
}

func TestCacheRechecksRedisBeforeDatabase(t *testing.T) {
	productValue, err := json.Marshal(product.Product{ID: 3, Name: "Tea", Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	statsValue, err := json.Marshal(product.Stats{ProductID: 3, Window: "24h", ViewCount: 42})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		key   string
		value []byte
		read  func(context.Context, *CachedProducts) error
	}{
		{name: "product", key: "singleflight:product:v2:3", value: productValue, read: func(ctx context.Context, r *CachedProducts) error {
			_, err := r.Get(ctx, 3)
			return err
		}},
		{name: "stats", key: "singleflight:product-stats:v1:3:24h", value: statsValue, read: func(ctx context.Context, r *CachedProducts) error {
			_, err := r.Stats(ctx, 3, "24h", nil)
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			store := &concurrentStore{getCalls: map[int64]int{}, statsCalls: map[string]int{}}
			cache := &delayedMissCache{
				fakeRedis:    fakeRedis{items: map[string][]byte{}},
				firstRead:    make(chan struct{}),
				releaseFirst: make(chan struct{}),
			}
			repo := newConcurrentProductCache(t, store, cache, nil)
			result := make(chan error, 1)
			go func() { result <- tc.read(ctx, repo) }()
			waitForSignal(t, cache.firstRead, "first Redis read")
			if err := cache.Set(ctx, tc.key, tc.value, time.Minute); err != nil {
				t.Fatal(err)
			}
			close(cache.releaseFirst)
			if err := waitForError(t, result, "read after late Redis fill"); err != nil {
				t.Fatalf("read after cache fill: %v", err)
			}
			getCalls, statCalls := store.reads()
			if cache.reads.Load() != 2 || getCalls != 0 || statCalls != 0 {
				t.Errorf("cache reads=%d, PostgreSQL loads=(%d,%d); want 2 cache reads and no SQL", cache.reads.Load(), getCalls, statCalls)
			}
		})
	}
}

func TestCacheLoadsDifferentKeysIndependently(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	entered := make(chan int64, 2)
	release := make(chan struct{})
	store := &concurrentStore{
		getCalls: map[int64]int{}, statsCalls: map[string]int{},
		onGet: func(ctx context.Context, id int64) error {
			entered <- id
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	}
	cache := &fakeRedis{items: map[string][]byte{}}
	repo := newConcurrentProductCache(t, store, cache, nil)
	results := make(chan error, 2)
	for _, id := range []int64{3, 4} {
		go func(id int64) {
			_, err := repo.Get(ctx, id)
			results <- err
		}(id)
	}
	seen := map[int64]bool{}
	for range 2 {
		select {
		case id := <-entered:
			seen[id] = true
		case <-ctx.Done():
			close(release)
			t.Fatal("different keys did not begin independent PostgreSQL loads")
		}
	}
	close(release)
	if !seen[3] || !seen[4] {
		t.Errorf("loaded product IDs = %v, want 3 and 4", seen)
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Errorf("independent load error: %v", err)
		}
	}
}

func TestCacheLoadsStatsWindowsAndKindsIndependently(t *testing.T) {
	for _, tc := range []struct {
		name     string
		readOne  func(context.Context, *CachedProducts) error
		readTwo  func(context.Context, *CachedProducts) error
		wantKeys map[string]bool
	}{
		{
			name: "different stats windows",
			readOne: func(ctx context.Context, cache *CachedProducts) error {
				_, err := cache.Stats(ctx, 3, "24h", nil)
				return err
			},
			readTwo: func(ctx context.Context, cache *CachedProducts) error {
				_, err := cache.Stats(ctx, 3, "7d", nil)
				return err
			},
			wantKeys: map[string]bool{"stats:3:24h": true, "stats:3:7d": true},
		},
		{
			name: "product and stats",
			readOne: func(ctx context.Context, cache *CachedProducts) error {
				_, err := cache.Get(ctx, 3)
				return err
			},
			readTwo: func(ctx context.Context, cache *CachedProducts) error {
				_, err := cache.Stats(ctx, 3, "24h", nil)
				return err
			},
			wantKeys: map[string]bool{"product:3": true, "stats:3:24h": true},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			entered := make(chan string, 2)
			release := make(chan struct{})
			releaseLoad := sync.OnceFunc(func() { close(release) })
			defer releaseLoad()
			block := func(ctx context.Context, key string) error {
				entered <- key
				select {
				case <-release:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			store := &concurrentStore{getCalls: map[int64]int{}, statsCalls: map[string]int{}}
			store.onGet = func(ctx context.Context, id int64) error {
				return block(ctx, fmt.Sprintf("product:%d", id))
			}
			store.onStats = func(ctx context.Context, id int64, window string) error {
				return block(ctx, fmt.Sprintf("stats:%d:%s", id, window))
			}
			cache := newConcurrentProductCache(t, store, &fakeRedis{items: map[string][]byte{}}, nil)
			results := make(chan error, 2)
			go func() { results <- tc.readOne(ctx, cache) }()
			go func() { results <- tc.readTwo(ctx, cache) }()

			seen := map[string]bool{}
			for range 2 {
				select {
				case key := <-entered:
					seen[key] = true
				case <-ctx.Done():
					t.Fatalf("second independent loader did not enter before first finished: %v", seen)
				}
			}
			releaseLoad()
			for range 2 {
				if err := waitForError(t, results, "independent read"); err != nil {
					t.Errorf("independent read: %v", err)
				}
			}
			if len(seen) != 2 || !seenKeysEqual(seen, tc.wantKeys) {
				t.Errorf("concurrent database keys = %v, want %v", seen, tc.wantKeys)
			}
		})
	}
}

func seenKeysEqual(got, want map[string]bool) bool {
	if len(got) != len(want) {
		return false
	}
	for key := range want {
		if !got[key] {
			return false
		}
	}
	return true
}

func TestCacheSharesDatabaseErrorAndRetriesNextMiss(t *testing.T) {
	databaseFailure := errors.New("database unavailable")
	entered := make(chan struct{})
	release := make(chan struct{})
	releaseLoad := sync.OnceFunc(func() { close(release) })
	defer releaseLoad()
	var attempts atomic.Int32
	store := &concurrentStore{getCalls: map[int64]int{}, statsCalls: map[string]int{}}
	store.onGet = func(ctx context.Context, _ int64) error {
		if attempts.Add(1) != 1 {
			return nil
		}
		close(entered)
		select {
		case <-release:
			return databaseFailure
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	redis := &fakeRedis{items: map[string][]byte{}}
	cache := newConcurrentProductCache(t, store, redis, nil)
	first := make(chan error, 1)
	go func() {
		_, err := cache.Get(context.Background(), 3)
		first <- err
	}()
	waitForSignal(t, entered, "first database load")
	follower := &waitingContext{Context: context.Background(), waiting: make(chan struct{})}
	second := make(chan error, 1)
	go func() {
		_, err := cache.Get(follower, 3)
		second <- err
	}()
	waitForSignal(t, follower.waiting, "follower joining failed load")
	releaseLoad()
	for _, result := range []<-chan error{first, second} {
		if err := waitForError(t, result, "shared database error"); !errors.Is(err, databaseFailure) {
			t.Errorf("shared error = %v, want database failure", err)
		}
	}
	productReads, _ := store.reads()
	if productReads != 1 || redis.writes() != 0 {
		t.Fatalf("after shared failure: SQL loads=%d, cache fills=%d; want 1 and 0", productReads, redis.writes())
	}
	found, err := cache.Get(context.Background(), 3)
	if err != nil || found.ID != 3 {
		t.Fatalf("retry = (%+v, %v), want product 3", found, err)
	}
	productReads, _ = store.reads()
	if productReads != 2 || redis.writes() != 1 {
		t.Errorf("after retry: SQL loads=%d, cache fills=%d; want 2 and 1", productReads, redis.writes())
	}
}

func TestCacheFallsBackOnBadSnapshotAndRedisFailures(t *testing.T) {
	for _, tc := range []struct {
		name       string
		initial    []byte
		getErr     error
		setErr     error
		wantLoads  int
		wantWrites int
	}{
		{name: "malformed JSON is replaced", initial: []byte("{broken"), wantLoads: 1, wantWrites: 1},
		{name: "Redis read failure does not fill cache", getErr: errors.New("read unavailable"), wantLoads: 2},
		{name: "failed SET allows later SQL reload", setErr: errors.New("write unavailable"), wantLoads: 2, wantWrites: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			redis := &fakeRedis{items: map[string][]byte{}, getErr: tc.getErr, setErr: tc.setErr}
			if tc.initial != nil {
				redis.items["singleflight:product:v2:3"] = tc.initial
			}
			store := &concurrentStore{getCalls: map[int64]int{}, statsCalls: map[string]int{}}
			cache := newConcurrentProductCache(t, store, redis, nil)
			for range 2 {
				found, err := cache.Get(context.Background(), 3)
				if err != nil || found.ID != 3 || found.Version != 1 {
					t.Fatalf("Get() = (%+v, %v), want database product", found, err)
				}
			}
			productReads, _ := store.reads()
			if productReads != tc.wantLoads || redis.writes() != tc.wantWrites {
				t.Errorf("SQL loads=%d, SET calls=%d; want %d and %d", productReads, redis.writes(), tc.wantLoads, tc.wantWrites)
			}
		})
	}
}

func TestCacheGroupsAreIndependentAcrossInstances(t *testing.T) {
	for _, instances := range []int{2, 3} {
		t.Run(fmt.Sprintf("%d instances", instances), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			redis := &fakeRedis{items: map[string][]byte{}}
			entered := make(chan int, instances)
			release := make(chan struct{})
			releaseLoad := sync.OnceFunc(func() { close(release) })
			defer releaseLoad()
			results := make(chan error, instances)
			stores := make([]*concurrentStore, instances)
			for instance := range instances {
				store := &concurrentStore{getCalls: map[int64]int{}, statsCalls: map[string]int{}}
				store.onGet = func(ctx context.Context, _ int64) error {
					entered <- instance
					select {
					case <-release:
						return nil
					case <-ctx.Done():
						return ctx.Err()
					}
				}
				stores[instance] = store
				cache := newConcurrentProductCache(t, store, redis, nil)
				go func() {
					found, err := cache.Get(ctx, 3)
					if err == nil && (found.ID != 3 || found.Version != 1) {
						err = fmt.Errorf("wrong product from instance %d: %+v", instance, found)
					}
					results <- err
				}()
			}
			seen := make(map[int]bool, instances)
			for range instances {
				select {
				case instance := <-entered:
					seen[instance] = true
				case <-ctx.Done():
					t.Fatalf("not all instances reached SQL before Redis fill: %v", seen)
				}
			}
			releaseLoad()
			for range instances {
				if err := waitForError(t, results, "instance read"); err != nil {
					t.Errorf("instance read: %v", err)
				}
			}
			for instance, store := range stores {
				productReads, _ := store.reads()
				if !seen[instance] || productReads != 1 {
					t.Errorf("instance %d SQL loads=%d, entered=%v; want 1 and true", instance, productReads, seen[instance])
				}
			}
			if redis.writes() != instances {
				t.Errorf("shared Redis SET calls=%d, want one per instance", redis.writes())
			}
		})
	}
}

func TestConcurrentNegativeCacheAndRedisOutage(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		sourceErr, redisErr, wantErr error
		writes                       int
	}{
		{name: "negative entry", sourceErr: application.ErrNotFound, wantErr: application.ErrNotFound, writes: 1},
		{name: "Redis outage", redisErr: errors.New("Redis unavailable")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			release := make(chan struct{})
			releaseLoad := sync.OnceFunc(func() { close(release) })
			defer releaseLoad()
			store := &concurrentStore{getCalls: map[int64]int{}, statsCalls: map[string]int{}}
			store.onGet = func(ctx context.Context, _ int64) error {
				select {
				case <-release:
					return tc.sourceErr
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			cache := &fakeRedis{items: map[string][]byte{}, getErr: tc.redisErr}
			repo := newConcurrentProductCache(t, store, cache, nil)
			results := make(chan error, 100)
			waiters := make([]*waitingContext, 100)
			for i := range 100 {
				waiter := &waitingContext{Context: ctx, waiting: make(chan struct{})}
				waiters[i] = waiter
				go func() { _, err := repo.Get(waiter, 3); results <- err }()
			}
			for _, w := range waiters {
				waitForSignal(t, w.waiting, "joining shared negative or fallback load")
			}
			releaseLoad()
			for range 100 {
				if err := waitForError(t, results, "shared result"); !errors.Is(err, tc.wantErr) {
					t.Fatalf("error = %v, want %v", err, tc.wantErr)
				}
			}
			reads, _ := store.reads()
			if reads != 1 || cache.writes() != tc.writes {
				t.Fatalf("source loads = %d, fills = %d", reads, cache.writes())
			}
		})
	}
}
