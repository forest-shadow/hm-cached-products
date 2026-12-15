package observability

import (
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type Metrics struct {
	registry              *prometheus.Registry
	httpRequests          *prometheus.CounterVec
	httpDuration          *prometheus.HistogramVec
	postgresQueries       *prometheus.CounterVec
	postgresDuration      *prometheus.HistogramVec
	cacheRequests         *prometheus.CounterVec
	cacheFills            *prometheus.CounterVec
	cacheInvalidation     *prometheus.CounterVec
	cacheLockEvents       *prometheus.CounterVec
	redisClientOperations *prometheus.CounterVec
	redisClientDuration   *prometheus.HistogramVec
}

func New() *Metrics {
	registry := prometheus.NewRegistry()

	durationBuckets := []float64{
		0.001,
		0.0025,
		0.005,
		0.01,
		0.025,
		0.05,
		0.1,
		0.25,
		0.5,
		1,
		2.5,
		5,
		10,
	}

	httpRequests := prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "http_requests_total",
			Help: "HTTP requests by route, method, and status.",
		},
		[]string{"route", "method", "status"},
	)
	httpDuration := prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "http_request_duration_seconds",
			Help:    "HTTP response time by route, method, and status.",
			Buckets: durationBuckets,
		},
		[]string{"route", "method", "status"},
	)

	postgresQueries := prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "postgres_queries_total",
			Help: "PostgreSQL statements by operation and result.",
		},
		[]string{"operation", "result"},
	)
	postgresDuration := prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "postgres_query_duration_seconds",
			Help:    "PostgreSQL statement time by operation.",
			Buckets: durationBuckets,
		},
		[]string{"operation"},
	)
	cacheRequests := prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "cache_requests_total",
			Help: "Cache lookups by cached data and result: hit, miss, or error.",
		},
		[]string{"cache", "result"},
	)
	cacheFills := prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "cache_fills_total",
			Help: "Cache fill attempts by cached data and result, including serialization failures.",
		},
		[]string{"cache", "result"},
	)
	cacheInvalidation := prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "cache_invalidation_total",
			Help: "Cache invalidation attempts by cached data and result, not by deleted key.",
		},
		[]string{"cache", "result"},
	)
	cacheLockEvents := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "cache_lock_events_total", Help: "Distributed cache fill lease events by cached data and result.",
	}, []string{"cache", "result"})
	redisClientOperations := prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "redis_client_operations_total",
			Help: "Application Redis client operations by operation and result: ok, miss, error, acquired, contended, released, or lost.",
		},
		[]string{"operation", "result"},
	)
	redisClientDuration := prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name: "redis_client_operation_duration_seconds",
			Help: "Application Redis client operation time in seconds, including pool waits and failures.",
			Buckets: []float64{
				0.0001, 0.00025, 0.0005, 0.001, 0.0025, 0.005, 0.01,
				0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10,
			},
		},
		[]string{"operation"},
	)

	registry.MustRegister(
		httpRequests,
		httpDuration,
		postgresQueries,
		postgresDuration,
		cacheRequests,
		cacheFills,
		cacheInvalidation,
		cacheLockEvents,
		redisClientOperations,
		redisClientDuration,

		// Standard collectors provide all Go runtime and process metrics needed
		// for the baseline out of the box: memory, GC, goroutines, CPU, and RSS.
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	)

	return &Metrics{
		registry:              registry,
		httpRequests:          httpRequests,
		httpDuration:          httpDuration,
		postgresQueries:       postgresQueries,
		postgresDuration:      postgresDuration,
		cacheRequests:         cacheRequests,
		cacheFills:            cacheFills,
		cacheInvalidation:     cacheInvalidation,
		cacheLockEvents:       cacheLockEvents,
		redisClientOperations: redisClientOperations,
		redisClientDuration:   redisClientDuration,
	}
}

// Handler returns an HTTP handler for the /metrics endpoint.
// On each request, it collects metrics from m.registry and exposes them
// in a Prometheus-compatible format.
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{})
}
