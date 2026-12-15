package observability

import "time"

// ObserveCacheEvent records the logical outcome reported by CachedProducts.
func (m *Metrics) ObserveCacheEvent(kind, operation, result string) {
	switch operation {
	case "get":
		m.cacheRequests.WithLabelValues(kind, result).Inc()
	case "set":
		m.cacheFills.WithLabelValues(kind, result).Inc()
	case "lock":
		m.cacheLockEvents.WithLabelValues(kind, result).Inc()
	case "delete":
		m.cacheInvalidation.WithLabelValues(kind, result).Inc()
	}
}

// ObserveRedisOperation records one client operation, including failed commands.
func (m *Metrics) ObserveRedisOperation(operation, result string, duration time.Duration) {
	m.redisClientOperations.WithLabelValues(operation, result).Inc()
	m.redisClientDuration.WithLabelValues(operation).Observe(duration.Seconds())
}
