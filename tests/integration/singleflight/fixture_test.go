//go:build integration

package singleflight_test

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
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
	barrierTimeout = 8 * time.Second
	httpTimeout    = 20 * time.Second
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
		pgcontainer.WithDatabase("products_singleflight_test"),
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
		 VALUES (3, 'Singleflight fixture', 3990, 1, '2026-01-01T00:00:00Z')`,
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

// Each mode owns one real HTTP API with production adapters and a fresh metrics
// registry. httptest allocates its listening port; no external API is required.
func (d dependencies) api(t *testing.T, clients int, enabled, diagnostics bool) (fixture, error) {
	t.Helper()
	db, err := postgres.Open(t.Context(), config.PostgresConfig{
		DSN:  d.dsn + "&application_name=singleflight_check_api",
		Pool: config.PoolConfig{MaxOpenConns: poolSize, MaxIdleConns: poolSize},
	})
	if err != nil {
		return fixture{}, err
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
		return fixture{}, err
	}
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Error(err)
		}
	})
	cache, err := cachedproducts.New(repository, repository, client, cachedproducts.Config{
		Namespace: fmt.Sprintf("singleflight_%t", enabled), TTL: cacheTTL, StatsTTL: cacheTTL,
		LoadTimeout:  loadTimeout,
		Singleflight: cachedproducts.SingleflightConfig{Enabled: enabled, LoadTimeout: loadTimeout},
	}, metrics.ObserveCacheEvent)
	if err != nil {
		return fixture{}, err
	}
	log, err := logger.New(logger.Config{Logger: config.LoggerConfig{Level: config.LogLevelError, Format: config.LogFormatJSON}})
	if err != nil {
		return fixture{}, err
	}
	handler, err := httpapi.New(log, application.NewService(cache, cache), metrics.Handler())
	if err != nil {
		return fixture{}, err
	}
	server := httptest.NewServer(metrics.HttpMiddleware(handler))
	t.Cleanup(server.Close)
	transport := &http.Transport{MaxConnsPerHost: clients + 2, MaxIdleConnsPerHost: clients + 2}
	t.Cleanup(transport.CloseIdleConnections)
	return fixture{client: &http.Client{Transport: transport, Timeout: httpTimeout}, db: d.db,
		url: server.URL, clients: clients, enabled: enabled, t: t, diagnostics: diagnostics}, nil
}
