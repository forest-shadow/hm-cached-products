package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jmoiron/sqlx"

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

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "load configuration:", err)
		os.Exit(1)
	}

	log, err := logger.New(logger.Config{App: cfg.App, Logger: cfg.Logger})
	if err != nil {
		fmt.Fprintln(os.Stderr, "create logger:", err)
		os.Exit(1)
	}

	err = run(cfg, log)
	if err != nil {
		log.Error("application failed", "error", err)
	}

	_ = log.Sync()

	if err != nil {
		os.Exit(1)
	}
}

func run(cfg config.Config, log *logger.Logger) error {
	const op = "api.run"

	metrics := observability.New()

	signalCtx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()

	db, productsRepo, err := newPostgresStorage(signalCtx, cfg.Postgres, metrics)
	if err != nil {
		return fmt.Errorf("%s: new postgres storage: %w", op, err)
	}
	defer db.Close()

	var productRepository application.ProductRepository = productsRepo
	var statsReader application.StatsReader = productsRepo
	if cfg.Redis.Addr != "" {
		redisClient, cachedProducts, err := newCachedProducts(cfg.Redis, cfg.Postgres.OperationTimeout, productsRepo, productsRepo, metrics)
		if err != nil {
			return fmt.Errorf("%s: new cached products: %w", op, err)
		}
		defer redisClient.Close()
		productRepository, statsReader = cachedProducts, cachedProducts
	}

	server, err := newHttpServer(cfg.HttpServer, productRepository, statsReader, metrics, log)
	if err != nil {
		return fmt.Errorf("%s: create HTTP handler: %w", op, err)
	}

	serveErr := make(chan error, 1)
	go func() { serveErr <- server.ListenAndServe() }()
	log.Info("starting HTTP server", "addr", cfg.HttpServer.Addr,
		"product_update_strategy", cfg.Postgres.ProductUpdateStrategy,
		"redis_cache_enabled", cfg.Redis.Addr != "")

	select {
	case <-signalCtx.Done():
	case err := <-serveErr:
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("%s: serve HTTP: %w", op, err)
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.HttpServer.ShutdownTimeout)
	defer cancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("%s: shutdown HTTP server: %w", op, err)
	}

	return nil
}

// newPostgresStorage transfers pool ownership to the caller only on success.
func newPostgresStorage(ctx context.Context, cfg config.PostgresConfig, metrics *observability.Metrics) (*sqlx.DB, *productsrepo.Repository, error) {
	startupCtx, cancel := context.WithTimeout(ctx, cfg.StartupTimeout)
	defer cancel()
	db, err := postgres.Open(startupCtx, config.PostgresConfig{
		DSN:  cfg.DSN,
		Pool: cfg.Pool,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("open PostgreSQL: %w", err)
	}
	repository := productsrepo.New(db, cfg.OperationTimeout, cfg.ProductUpdateStrategy, metrics.ObservePostgresQuery)
	metrics.RegisterDBPoolMetrics(db.Stats)
	return db, repository, nil
}

// newCachedProducts transfers Redis client ownership to the caller only on success.
func newCachedProducts(
	cfg config.RedisCacheConfig,
	loadTimeout time.Duration,
	products application.ProductRepository,
	stats application.StatsReader,
	metrics *observability.Metrics,
) (*redis.Client, *cachedproducts.CachedProducts, error) {
	client, err := redis.NewClient(cfg.Addr, cfg.Timeout, metrics.ObserveRedisOperation)
	if err != nil {
		return nil, nil, fmt.Errorf("create Redis client: %w", err)
	}
	cachedProducts, err := cachedproducts.New(products, stats, client, cachedproducts.Config{
		Namespace:    cfg.Namespace,
		TTL:          cfg.TTL,
		StatsTTL:     cfg.StatsTTL,
		LoadTimeout:  loadTimeout,
		Singleflight: cachedproducts.SingleflightConfig{
			Enabled: cfg.Singleflight.Enabled,
			LoadTimeout: cfg.Singleflight.LoadTimeout,
		},
		DistributedLock: cachedproducts.DistributedLockConfig{
			Enabled: cfg.DistributedLock.Enabled, 
			LeaseTTL: cfg.DistributedLock.LeaseTTL,
			WaitTimeout: cfg.DistributedLock.WaitTimeout, 
			PollInterval: cfg.DistributedLock.PollInterval,
			ReleaseTimeout: cfg.Timeout,
		},
	}, metrics.ObserveCacheEvent)
	if err != nil {
		_ = client.Close()
		return nil, nil, fmt.Errorf("create cached products: %w", err)
	}
	return client, cachedProducts, nil
}

func newHttpServer(
	cfg config.HttpServerConfig,
	products application.ProductRepository,
	stats application.StatsReader,
	metrics *observability.Metrics,
	logger *logger.Logger,
) (*http.Server, error) {
	productService := application.NewService(products, stats)
	apiHandler, err := httpapi.New(logger, productService, metrics.Handler())
	if err != nil {
		return nil, err
	}

	instrumentedHandler := metrics.HttpMiddleware(apiHandler)
	return &http.Server{
		Addr:              cfg.Addr,
		Handler:           instrumentedHandler,
		ReadTimeout:       cfg.ReadTimeout,
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
	}, nil
}
