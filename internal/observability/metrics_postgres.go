package observability

import (
	"database/sql"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

func (m *Metrics) ObservePostgresQuery(operation, result string, duration time.Duration) {
	m.postgresQueries.WithLabelValues(operation, result).Inc()
	m.postgresDuration.WithLabelValues(operation).Observe(duration.Seconds())
}

func (m *Metrics) RegisterDBPoolMetrics(dbStats func() sql.DBStats) {
	connectionStats := []struct {
		state string
		value func(sql.DBStats) float64
	}{
		{state: "open", value: func(stats sql.DBStats) float64 {
			return float64(stats.OpenConnections)
		}},
		{state: "in_use", value: func(stats sql.DBStats) float64 {
			return float64(stats.InUse)
		}},
		{state: "idle", value: func(stats sql.DBStats) float64 {
			return float64(stats.Idle)
		}},
	}

	for _, connectionStat := range connectionStats {
		m.registry.MustRegister(prometheus.NewGaugeFunc(
			prometheus.GaugeOpts{
				Name:        "postgres_pool_connections",
				Help:        "PostgreSQL pool connections by state.",
				ConstLabels: prometheus.Labels{"state": connectionStat.state},
			},
			func() float64 {
				return connectionStat.value(dbStats())
			},
		))
	}

	m.registry.MustRegister(prometheus.NewGaugeFunc(
		prometheus.GaugeOpts{
			Name: "postgres_pool_wait_count",
			Help: "Total number of waits for a PostgreSQL pool connection.",
		},
		func() float64 {
			return float64(dbStats().WaitCount)
		},
	))
	m.registry.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{
		Name: "postgres_pool_max_open_connections",
		Help: "Configured maximum number of open connections in the API PostgreSQL pool.",
	}, func() float64 { return float64(dbStats().MaxOpenConnections) }))
	m.registry.MustRegister(prometheus.NewCounterFunc(prometheus.CounterOpts{
		Name: "postgres_pool_wait_duration_seconds_total",
		Help: "Cumulative time spent waiting for an API PostgreSQL pool connection in this process.",
	}, func() float64 { return dbStats().WaitDuration.Seconds() }))
}
