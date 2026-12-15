//go:build integration

package products

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/forest-shadow/hm-cached-products/internal/adapters/redis"
	"github.com/forest-shadow/hm-cached-products/internal/application"
	"github.com/forest-shadow/hm-cached-products/internal/observability"
	"github.com/forest-shadow/hm-cached-products/internal/product"
)

// TestCachedProductsIntegration exercises the stage 2 contract with real Redis
// and a fake source repository whose read counts distinguish misses from hits.
func TestCachedProductsIntegration(t *testing.T) {
	addr, stopRedis := startIntegrationRedis(t)
	probe := goredis.NewClient(&goredis.Options{Addr: addr, ContextTimeoutEnabled: true})
	t.Cleanup(func() { _ = probe.Close() })

	newFixture := func(t *testing.T, ttl, statsTTL time.Duration) (*fakeRepo, *CachedProducts, *observability.Metrics) {
		t.Helper()
		metrics := observability.New()
		client, err := redis.NewClient(addr, time.Second, metrics.ObserveRedisOperation)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = client.Close() })
		store := &fakeRepo{item: product.Product{
			ID: 3, Name: "Tea", Price: 10, Version: 1,
			UpdatedAt: time.Date(2026, 1, 1, 12, 0, 0, 123, time.UTC),
		}}
		cachedProducts, err := New(store, store, client, Config{
			Namespace: strings.ReplaceAll(t.Name(), "/", "_"),
			TTL:       ttl, StatsTTL: statsTTL,
		}, metrics.ObserveCacheEvent)
		if err != nil {
			t.Fatal(err)
		}
		return store, cachedProducts, metrics
	}
	assertMetrics := func(t *testing.T, metrics *observability.Metrics, want ...string) string {
		t.Helper()
		response := httptest.NewRecorder()
		metrics.Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil))
		if response.Code != http.StatusOK {
			t.Fatalf("metrics status = %d, want 200", response.Code)
		}
		body := response.Body.String()
		for _, line := range want {
			if !strings.Contains(body, line+"\n") {
				t.Errorf("metrics response is missing %q", line)
			}
		}
		return body
	}

	t.Run("reads populate Redis and then hit each cached value", func(t *testing.T) {
		store, cachedProducts, metrics := newFixture(t, 10*time.Second, 30*time.Second)
		for range 2 {
			found, err := cachedProducts.Get(t.Context(), 3)
			if err != nil || found != store.item {
				t.Fatalf("Get() = (%+v, %v), want source product %+v", found, err, store.item)
			}
			for _, window := range statsWindows {
				stats, err := cachedProducts.Stats(t.Context(), 3, window, nil)
				want := product.Stats{ProductID: 3, Window: window, ViewCount: 42}
				if err != nil || stats != want {
					t.Fatalf("Stats(%q) = (%+v, %v), want %+v", window, stats, err, want)
				}
			}
		}
		if store.getCalls != 1 || store.statsCalls != len(statsWindows) {
			t.Fatalf("source reads: product=%d, stats=%d; want one per cached value", store.getCalls, store.statsCalls)
		}
		assertMetrics(t, metrics,
			`cache_requests_total{cache="product",result="miss"} 1`,
			`cache_requests_total{cache="product",result="hit"} 1`,
			`cache_requests_total{cache="stats",result="miss"} 5`,
			`cache_requests_total{cache="stats",result="hit"} 5`,
			`cache_fills_total{cache="product",result="ok"} 1`,
			`cache_fills_total{cache="stats",result="ok"} 5`,
			`redis_client_operations_total{operation="get",result="miss"} 6`,
			`redis_client_operations_total{operation="get",result="ok"} 6`,
			`redis_client_operations_total{operation="set",result="ok"} 6`,
			`redis_client_operation_duration_seconds_count{operation="get"} 12`,
			`redis_client_operation_duration_seconds_count{operation="set"} 6`,
		)
		for _, tc := range []struct {
			key string
			ttl time.Duration
		}{
			{cachedProducts.keys.product(3), 11 * time.Second},
			{cachedProducts.keys.stats(3, "24h"), 30 * time.Second},
		} {
			ttl, err := probe.PTTL(t.Context(), tc.key).Result()
			if err != nil || ttl <= tc.ttl/2 || ttl > tc.ttl {
				t.Errorf("PTTL(%q) = (%v, %v), want (%v, %v]", tc.key, ttl, err, tc.ttl/2, tc.ttl)
			}
		}
	})

	for _, tc := range []struct {
		name  string
		write func(context.Context, *CachedProducts) error
	}{
		{"create", func(ctx context.Context, c *CachedProducts) error {
			_, err := c.Create(ctx, product.Input{Name: "Tea", Price: 10})
			return err
		}},
		{"update", func(ctx context.Context, c *CachedProducts) error {
			_, err := c.Update(ctx, 3, 1, product.Input{Name: "Coffee"})
			return err
		}},
		{"delete", func(ctx context.Context, c *CachedProducts) error { return c.Delete(ctx, 3) }},
	} {
		t.Run(tc.name+" invalidates only after a successful source write", func(t *testing.T) {
			store, cachedProducts, metrics := newFixture(t, 30*time.Second, 30*time.Second)
			if _, err := cachedProducts.Get(t.Context(), 3); err != nil {
				t.Fatal(err)
			}
			for _, window := range statsWindows {
				if _, err := cachedProducts.Stats(t.Context(), 3, window, nil); err != nil {
					t.Fatal(err)
				}
			}
			keys := cachedProducts.keys.invalidationKeys(3)
			store.writeErr = application.ErrConflict
			if err := tc.write(t.Context(), cachedProducts); !errors.Is(err, application.ErrConflict) {
				t.Fatalf("failed write error = %v, want conflict", err)
			}
			if count, err := probe.Exists(t.Context(), keys...).Result(); err != nil || count != int64(len(keys)) {
				t.Fatalf("cached keys after failed write = (%d, %v), want all %d", count, err, len(keys))
			}
			if body := assertMetrics(t, metrics); strings.Contains(body, "cache_invalidation_total{") {
				t.Error("failed source write recorded a cache invalidation")
			}
			store.writeErr = nil
			if err := tc.write(t.Context(), cachedProducts); err != nil {
				t.Fatalf("successful write error = %v", err)
			}
			if count, err := probe.Exists(t.Context(), keys...).Result(); err != nil || count != 0 {
				t.Fatalf("cached keys after successful write = (%d, %v), want none", count, err)
			}
			assertMetrics(t, metrics,
				`cache_invalidation_total{cache="product",result="ok"} 1`,
				`cache_invalidation_total{cache="stats",result="ok"} 1`,
				`redis_client_operations_total{operation="delete",result="ok"} 1`,
				`redis_client_operation_duration_seconds_count{operation="delete"} 1`,
			)
			if tc.name == "update" {
				found, err := cachedProducts.Get(t.Context(), 3)
				if err != nil || found.Name != "Coffee" || found.Version != 2 || store.getCalls != 2 {
					t.Fatalf("Get() after update = (%+v, %v), source reads=%d; want fresh Coffee", found, err, store.getCalls)
				}
				if _, err := cachedProducts.Stats(t.Context(), 3, "24h", nil); err != nil {
					t.Fatal(err)
				}
				if store.statsCalls != len(statsWindows)+1 {
					t.Fatalf("stats source reads = %d, want reload after update", store.statsCalls)
				}
			}
		})
	}

	t.Run("missing products are negatively cached but missing statistics are not", func(t *testing.T) {
		store, cachedProducts, _ := newFixture(t, 10*time.Second, 10*time.Second)
		store.getErr, store.statsErr = application.ErrNotFound, application.ErrNotFound
		for range 2 {
			if _, err := cachedProducts.Get(t.Context(), 3); !errors.Is(err, application.ErrNotFound) {
				t.Fatalf("Get() error = %v, want not found", err)
			}
			if _, err := cachedProducts.Stats(t.Context(), 3, "24h", nil); !errors.Is(err, application.ErrNotFound) {
				t.Fatalf("Stats() error = %v, want not found", err)
			}
		}
		if store.getCalls != 1 || store.statsCalls != 2 {
			t.Fatalf("source reads = (%d, %d), want one product read and two statistics reads", store.getCalls, store.statsCalls)
		}
		if ttl, err := probe.PTTL(t.Context(), cachedProducts.keys.product(3)).Result(); err != nil || ttl < 14*time.Second || ttl > 30*time.Second {
			t.Fatalf("negative cache TTL=(%v,%v), want approximately [15s,30s]", ttl, err)
		}
		for _, key := range cachedProducts.keys.invalidationKeys(3)[1:] {
			if _, err := cachedProducts.cache.Get(t.Context(), key); !errors.Is(err, redis.ErrNotFound) {
				t.Errorf("Get(%q) error = %v, want cache miss", key, err)
			}
		}
	})

	t.Run("expired product and statistics are loaded again", func(t *testing.T) {
		store, cachedProducts, _ := newFixture(t, 500*time.Millisecond, time.Second)
		load := func() {
			t.Helper()
			if _, err := cachedProducts.Get(t.Context(), 3); err != nil {
				t.Fatal(err)
			}
			if _, err := cachedProducts.Stats(t.Context(), 3, "24h", nil); err != nil {
				t.Fatal(err)
			}
		}
		load()
		keys := []string{cachedProducts.keys.product(3), cachedProducts.keys.stats(3, "24h")}
		if count, err := probe.Exists(t.Context(), keys...).Result(); err != nil || count != 2 {
			t.Fatalf("populated keys = (%d, %v), want two", count, err)
		}
		expiryCtx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		ticker := time.NewTicker(25 * time.Millisecond)
		defer ticker.Stop()
		for {
			count, err := probe.Exists(expiryCtx, keys...).Result()
			if err != nil {
				t.Fatalf("check expiration: %v", err)
			}
			if count == 0 {
				break
			}
			select {
			case <-ticker.C:
			case <-expiryCtx.Done():
				t.Fatal("cached product and statistics did not expire within five seconds")
			}
		}
		load()
		if store.getCalls != 2 || store.statsCalls != 2 {
			t.Fatalf("source reads after expiration = (%d, %d), want two each", store.getCalls, store.statsCalls)
		}
	})

	t.Run("malformed JSON is a cache error despite a successful Redis read", func(t *testing.T) {
		store, cachedProducts, metrics := newFixture(t, 10*time.Second, 10*time.Second)
		if err := probe.Set(t.Context(), cachedProducts.keys.product(3), "{broken", time.Minute).Err(); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			found, err := cachedProducts.Get(t.Context(), 3)
			if err != nil || found != store.item {
				t.Fatalf("Get() = (%+v, %v), want source product", found, err)
			}
		}
		if store.getCalls != 1 {
			t.Fatalf("source reads = %d, want one to repair the cache", store.getCalls)
		}
		assertMetrics(t, metrics,
			`cache_requests_total{cache="product",result="error"} 1`,
			`cache_requests_total{cache="product",result="hit"} 1`,
			`cache_fills_total{cache="product",result="ok"} 1`,
			`redis_client_operations_total{operation="get",result="ok"} 2`,
		)
	})

	t.Run("Redis outage does not hide source results", func(t *testing.T) {
		store, cachedProducts, metrics := newFixture(t, 10*time.Second, 10*time.Second)
		if err := stopRedis(t.Context()); err != nil {
			t.Fatalf("stop Redis: %v", err)
		}
		found, err := cachedProducts.Get(t.Context(), 3)
		if err != nil || found != store.item {
			t.Fatalf("Get() without Redis = (%+v, %v), want source product", found, err)
		}
		stats, err := cachedProducts.Stats(t.Context(), 3, "24h", nil)
		if err != nil || stats.ProductID != 3 || stats.ViewCount != 42 || stats.Window != "24h" {
			t.Fatalf("Stats() without Redis = (%+v, %v), want source statistics", stats, err)
		}
		if store.getCalls != 1 || store.statsCalls != 1 {
			t.Errorf("source reads without Redis = (%d, %d), want one each", store.getCalls, store.statsCalls)
		}
		updated, err := cachedProducts.Update(t.Context(), 3, 1, product.Input{Name: "Coffee"})
		if err != nil || updated.Name != "Coffee" || updated.Version != 2 {
			t.Fatalf("Update() without Redis = (%+v, %v), want successful source write", updated, err)
		}
		body := assertMetrics(t, metrics,
			`cache_requests_total{cache="product",result="error"} 1`,
			`cache_requests_total{cache="stats",result="error"} 1`,
			`redis_client_operations_total{operation="get",result="error"} 2`,
			`redis_client_operation_duration_seconds_count{operation="get"} 2`,
			`cache_invalidation_total{cache="product",result="error"} 1`,
			`cache_invalidation_total{cache="stats",result="error"} 1`,
			`redis_client_operations_total{operation="delete",result="error"} 1`,
			`redis_client_operation_duration_seconds_count{operation="delete"} 1`,
		)
		if strings.Contains(body, "cache_fills_total{") {
			t.Error("unavailable Redis triggered a cache fill attempt")
		}
	})
}

// A supplied server binary runs in a private temporary directory. Otherwise
// Testcontainers starts the pinned Compose version. Both paths own their server
// and may stop it to verify outage behavior; existing Redis instances are unused.
func startIntegrationRedis(t *testing.T) (string, func(context.Context) error) {
	t.Helper()
	if binary := os.Getenv("REDIS_TEST_SERVER"); binary != "" {
		return startLocalIntegrationRedis(t, binary)
	}
	startupCtx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	container, err := testcontainers.GenericContainer(startupCtx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			// Keep this image aligned with the redis service in compose.yaml.
			Image:        "redis:8.12.1-alpine@sha256:87c61606a75b9881ae72965b6c1e3a6d676294877cad108035812c34b06b7434",
			ExposedPorts: []string{"6379/tcp"},
			Cmd:          []string{"redis-server", "--save", "", "--appendonly", "no"},
			WaitingFor:   wait.ForListeningPort("6379/tcp").WithStartupTimeout(time.Minute),
		},
		Started: true,
	})
	testcontainers.CleanupContainer(t, container)
	if err != nil {
		t.Fatalf("start Redis container: %v", err)
	}
	host, err := container.Host(startupCtx)
	if err != nil {
		t.Fatal(err)
	}
	port, err := container.MappedPort(startupCtx, "6379/tcp")
	if err != nil {
		t.Fatal(err)
	}
	addr := net.JoinHostPort(host, port.Port())

	return addr, func(ctx context.Context) error { return container.Stop(ctx, nil) }
}

func startLocalIntegrationRedis(t *testing.T, binary string) (string, func(context.Context) error) {
	t.Helper()
	version, err := exec.Command(binary, "--version").CombinedOutput()
	if err != nil || !strings.Contains(string(version), "v=8.12.1 ") {
		t.Fatalf("REDIS_TEST_SERVER must be Redis 8.12.1: %v: %s", err, version)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	logFile := filepath.Join(dir, "redis.log")
	log, err := os.Create(logFile)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = log.Close() })
	cmd := exec.Command(binary, "--bind", "127.0.0.1", "--port", port, "--dir", dir, "--save", "", "--appendonly", "no")
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	stop := func(ctx context.Context) error {
		select {
		case <-done:
			return nil
		default:
		}
		if err := cmd.Process.Signal(os.Interrupt); err != nil && err != os.ErrProcessDone {
			return err
		}
		select {
		case <-done:
			return nil
		case <-ctx.Done():
			_ = cmd.Process.Kill()
			<-done
			return ctx.Err()
		}
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := stop(ctx); err != nil {
			t.Errorf("stop local Redis: %v", err)
		}
		if t.Failed() {
			body, _ := os.ReadFile(logFile)
			t.Logf("local Redis log:\n%s", body)
		}
	})
	probe := goredis.NewClient(&goredis.Options{Addr: addr, DialTimeout: 50 * time.Millisecond, ReadTimeout: 50 * time.Millisecond, MaxRetries: -1})
	defer probe.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err := probe.Ping(ctx).Err(); err == nil {
			return addr, stop
		}
		select {
		case <-done:
			t.Fatal("local Redis exited during startup")
		case <-ctx.Done():
			t.Fatal("local Redis did not become ready")
		case <-ticker.C:
		}
	}
}

func TestRedisLeaseOwnershipIntegration(t *testing.T) {
	addr, _ := startIntegrationRedis(t)
	client, err := redis.NewClient(addr, time.Second, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	raw := goredis.NewClient(&goredis.Options{Addr: addr})
	defer raw.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	key := "lease-integration:lock"
	if acquired, err := client.TryAcquire(ctx, key, "old", time.Minute); err != nil || !acquired {
		t.Fatalf("first acquire = %v, %v", acquired, err)
	}
	if acquired, err := client.TryAcquire(ctx, key, "new", time.Minute); err != nil || acquired {
		t.Fatalf("contended acquire = %v, %v", acquired, err)
	}
	if removed, err := client.Release(ctx, key, "new"); err != nil || removed {
		t.Fatalf("non-owner release = %v, %v", removed, err)
	}
	// Shorten the actual lease and wait for expiration, without assuming scheduler timing.
	if err := raw.PExpire(ctx, key, 10*time.Millisecond).Err(); err != nil {
		t.Fatal(err)
	}
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		exists, err := raw.Exists(ctx, key).Result()
		if err != nil {
			t.Fatal(err)
		}
		if exists == 0 {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-ticker.C:
		}
	}
	if acquired, err := client.TryAcquire(ctx, key, "new", time.Minute); err != nil || !acquired {
		t.Fatalf("acquire after expiry = %v, %v", acquired, err)
	}
	if removed, err := client.Release(ctx, key, "old"); err != nil || removed {
		t.Fatalf("expired owner release = %v, %v", removed, err)
	}
	if value, err := raw.Get(ctx, key).Result(); err != nil || value != "new" {
		t.Fatalf("new lease = %q, %v", value, err)
	}
	if removed, err := client.Release(ctx, key, "new"); err != nil || !removed {
		t.Fatalf("owner release = %v, %v", removed, err)
	}
}

func TestDistributedLockWithRealRedisIntegration(t *testing.T) {
	addr, _ := startIntegrationRedis(t)
	for _, kind := range []string{"product", "stats"} {
		t.Run(kind, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			entered := make(chan struct{}, 3)
			release := make(chan struct{})
			defer func() {
				select {
				case <-release:
				default:
					close(release)
				}
			}()
			source := &concurrentStore{getCalls: map[int64]int{}, statsCalls: map[string]int{}}
			source.onGet = func(ctx context.Context, _ int64) error {
				entered <- struct{}{}
				select {
				case <-release:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			source.onStats = func(ctx context.Context, _ int64, _ string) error { return source.onGet(ctx, 3) }
			repos := make([]*CachedProducts, 3)
			contended := make(chan struct{}, 3)
			for i := range repos {
				client, err := redis.NewClient(addr, time.Second, nil)
				if err != nil {
					t.Fatal(err)
				}
				defer client.Close()
				repos[i], err = New(source, source, client, Config{
					Namespace: "real_stampede_" + kind, TTL: time.Minute, StatsTTL: time.Minute,
					Singleflight:    SingleflightConfig{Enabled: true, LoadTimeout: 5 * time.Second},
					DistributedLock: DistributedLockConfig{Enabled: true, LeaseTTL: 6 * time.Second, WaitTimeout: 3 * time.Second, PollInterval: 5 * time.Millisecond, ReleaseTimeout: time.Second},
				}, func(_ string, op, result string) {
					if op == "lock" && result == "contended" {
						contended <- struct{}{}
					}
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			results := make(chan error, 100)
			for i := range 100 {
				go func() {
					repo := repos[i%3]
					if kind == "product" {
						found, err := repo.Get(ctx, 3)
						if err == nil && found.ID != 3 {
							err = fmt.Errorf("wrong product: %+v", found)
						}
						results <- err
					} else {
						found, err := repo.Stats(ctx, 3, "24h", nil)
						if err == nil && (found.ProductID != 3 || found.Window != "24h") {
							err = fmt.Errorf("wrong stats: %+v", found)
						}
						results <- err
					}
				}()
			}
			waitForSignal(t, entered, "source load with real Redis")
			for range 2 {
				waitForSignal(t, contended, "real Redis lease contention")
			}
			close(release)
			for range 100 {
				if err := waitForError(t, results, "real Redis result"); err != nil {
					t.Fatal(err)
				}
			}
			products, stats := source.reads()
			t.Logf("instances=3 callers=100 kind=%s source_loads=%d", kind, products+stats)
			if kind == "product" && (products != 1 || stats != 0) || kind == "stats" && (products != 0 || stats != 1) {
				t.Fatalf("SQL source loads = product %d, stats %d; want one %s", products, stats, kind)
			}
		})
	}
}
