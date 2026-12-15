//go:build integration

package distributedlock_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
	"github.com/testcontainers/testcontainers-go"
	pgcontainer "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/forest-shadow/hm-cached-products/internal/adapters/httpapi"
	"github.com/forest-shadow/hm-cached-products/internal/adapters/postgres"
	productsrepo "github.com/forest-shadow/hm-cached-products/internal/adapters/postgres/products"
	"github.com/forest-shadow/hm-cached-products/internal/adapters/redis"
	cachedproducts "github.com/forest-shadow/hm-cached-products/internal/adapters/redis/products"
	"github.com/forest-shadow/hm-cached-products/internal/application"
	"github.com/forest-shadow/hm-cached-products/internal/config"
	"github.com/forest-shadow/hm-cached-products/internal/logger"
	"github.com/forest-shadow/hm-cached-products/internal/observability"
)

const (
	postgresImage  = "postgres:19.0-bookworm@sha256:f8b826440669ad283328d2ac8326682539eddd91867904ad5abf4ec19269d241"
	redisImage     = "redis:8.12.1-alpine@sha256:87c61606a75b9881ae72965b6c1e3a6d676294877cad108035812c34b06b7434"
	poolSize       = 20
	loadTimeout    = 15 * time.Second
	cacheTTL       = 5 * time.Minute
	redisTimeout   = time.Second
	barrierTimeout = 5 * time.Second
	httpTimeout    = 20 * time.Second
	apiInstances   = 3
	leaseTTL       = 20 * time.Second
	leaseWait      = 10 * time.Second
	pollInterval   = 25 * time.Millisecond
	fallbackWait   = 500 * time.Millisecond
)

type dependencies struct {
	db        *sql.DB
	dsn       string
	redisAddr string
}

func startDependencies(t *testing.T) (dependencies, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	pg, err := pgcontainer.Run(ctx, postgresImage,
		pgcontainer.WithDatabase("products_distributed_lock_test"),
		pgcontainer.WithUsername("postgres"), pgcontainer.WithPassword("postgres"),
		pgcontainer.BasicWaitStrategies())
	if pg != nil {
		testcontainers.CleanupContainer(t, pg)
	}
	if err != nil {
		return dependencies{}, fmt.Errorf("start PostgreSQL: %w", err)
	}
	dsn, err := pg.ConnectionString(ctx, "sslmode=disable", "connect_timeout=5")
	if err != nil {
		return dependencies{}, err
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return dependencies{}, err
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	db.SetMaxOpenConns(2) // The barrier and its pg_stat_activity probe use separate connections.
	provider, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("../../../migrations"))
	if err != nil {
		return dependencies{}, err
	}
	if _, err := provider.Up(ctx); err != nil {
		return dependencies{}, err
	}
	// Replace time-relative migration seeds with the exact same fixed data in both modes.
	for _, query := range []string{
		`TRUNCATE products, product_views RESTART IDENTITY`,
		`INSERT INTO products (id, name, price, version, updated_at)
		 VALUES (3, 'Distributed lock fixture', 3990, 1, '2026-01-01T00:00:00Z')`,
		`INSERT INTO product_views (product_id, viewed_at)
		 VALUES (3, '2026-01-02T00:00:00Z'), (3, '2026-01-03T00:00:00Z')`,
	} {
		if _, err := db.ExecContext(ctx, query); err != nil {
			return dependencies{}, err
		}
	}
	rc, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image: redisImage, ExposedPorts: []string{"6379/tcp"},
			WaitingFor: wait.ForLog("Ready to accept connections").WithStartupTimeout(time.Minute),
		}, Started: true,
	})
	if rc != nil {
		testcontainers.CleanupContainer(t, rc)
	}
	if err != nil {
		return dependencies{}, fmt.Errorf("start Redis: %w", err)
	}
	addr, err := rc.Endpoint(ctx, "")
	if err != nil {
		return dependencies{}, err
	}
	return dependencies{db: db, dsn: dsn, redisAddr: addr}, nil
}

type api struct {
	client *http.Client
	url    string
	name   string
	cache  *observedClient
}

// Delegate every operation to the real client. This diagnostic distinguishes a
// caller's expired polling budget from unrelated Redis errors, whose production
// metric intentionally uses the same result="error" label.
type observedClient struct {
	*redis.Client
	getCallerDeadlineErrors atomic.Int64
}

func (c *observedClient) Get(ctx context.Context, key string) ([]byte, error) {
	value, err := c.Client.Get(ctx, key)
	if deadline, ok := ctx.Deadline(); err != nil && ok && !time.Now().Before(deadline) {
		var timeout net.Error
		if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &timeout) && timeout.Timeout()) {
			c.getCallerDeadlineErrors.Add(1)
		}
	}
	return value, err
}

type cluster struct {
	apis []api
	db   *sql.DB
}

func (d dependencies) cluster(t *testing.T, namespace string, enabled bool, waitBudget time.Duration, clientsPerAPI int) (cluster, error) {
	c := cluster{db: d.db}
	for i := range apiInstances {
		instance, err := d.api(t, fmt.Sprintf("distributed_lock_check_%d", i), namespace, enabled, waitBudget, clientsPerAPI)
		if err != nil {
			return c, err
		}
		c.apis = append(c.apis, instance)
	}
	return c, nil
}

// Every API owns its pool, Redis client, local flight group and registry.
// Only PostgreSQL, Redis and the namespace are shared within a case.
func (d dependencies) api(t *testing.T, name, namespace string, enabled bool, waitBudget time.Duration, clients int) (api, error) {
	t.Helper()
	db, err := postgres.Open(t.Context(), config.PostgresConfig{
		DSN:  d.dsn + "&application_name=" + name,
		Pool: config.PoolConfig{MaxOpenConns: poolSize, MaxIdleConns: poolSize},
	})
	if err != nil {
		return api{}, err
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	metrics := observability.New()
	metrics.RegisterDBPoolMetrics(db.Stats)
	repository := productsrepo.New(db, loadTimeout, config.ProductUpdateVersioned, metrics.ObservePostgresQuery)
	client, err := redis.NewClient(d.redisAddr, redisTimeout, metrics.ObserveRedisOperation)
	if err != nil {
		return api{}, err
	}
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Error(err)
		}
	})
	observed := &observedClient{Client: client}
	cache, err := cachedproducts.New(repository, repository, observed, cachedproducts.Config{
		Namespace: namespace, TTL: cacheTTL, StatsTTL: cacheTTL,
		LoadTimeout:  loadTimeout,
		Singleflight: cachedproducts.SingleflightConfig{Enabled: true, LoadTimeout: loadTimeout},
		DistributedLock: cachedproducts.DistributedLockConfig{
			Enabled: enabled, LeaseTTL: leaseTTL, WaitTimeout: waitBudget,
			PollInterval: pollInterval, ReleaseTimeout: redisTimeout,
		},
	}, metrics.ObserveCacheEvent)
	if err != nil {
		return api{}, err
	}
	log, err := logger.New(logger.Config{Logger: config.LoggerConfig{Level: config.LogLevelError, Format: config.LogFormatJSON}})
	if err != nil {
		return api{}, err
	}
	handler, err := httpapi.New(log, application.NewService(cache, cache), metrics.Handler())
	if err != nil {
		return api{}, err
	}
	server := httptest.NewServer(metrics.HttpMiddleware(handler))
	t.Cleanup(server.Close)
	transport := &http.Transport{MaxConnsPerHost: clients + 2, MaxIdleConnsPerHost: clients + 2}
	t.Cleanup(transport.CloseIdleConnections)
	return api{client: &http.Client{Transport: transport, Timeout: httpTimeout}, url: server.URL, name: name, cache: observed}, nil
}

// Probe each pool independently; a total of three waits alone would not prove
// that all three independent local groups reached the source.
func (c cluster) blocked(ctx context.Context) ([]int, error) {
	result := make([]int, len(c.apis))
	for i, a := range c.apis {
		err := c.db.QueryRowContext(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND application_name = $1
			AND wait_event_type = 'Lock' AND state = 'active'`, a.name).Scan(&result[i])
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}
