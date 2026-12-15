package observability

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCacheAndRedisMetricsExposition(t *testing.T) {
	metrics := New()
	for _, event := range []struct{ kind, operation, result string }{
		{"product", "get", "miss"},
		{"product", "get", "miss"},
		{"product", "get", "hit"},
		{"product", "get", "error"},
		{"stats", "get", "hit"},
		{"product", "set", "ok"},
		{"stats", "set", "error"},
		{"product", "delete", "ok"},
		{"stats", "delete", "ok"},
		{"product", "delete", "error"},
		{"stats", "delete", "error"},
		{"product", "lock", "acquired"},
		{"stats", "lock", "fallback"},
	} {
		metrics.ObserveCacheEvent(event.kind, event.operation, event.result)
	}
	metrics.ObserveRedisOperation("get", "ok", 250*time.Millisecond)
	metrics.ObserveRedisOperation("get", "miss", 500*time.Millisecond)
	metrics.ObserveRedisOperation("get", "error", 250*time.Millisecond)
	metrics.ObserveRedisOperation("set", "ok", 250*time.Millisecond)
	metrics.ObserveRedisOperation("delete", "error", 500*time.Millisecond)

	response := httptest.NewRecorder()
	metrics.Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("metrics status = %d, want 200", response.Code)
	}
	body := response.Body.String()
	for _, want := range []string{
		`cache_lock_events_total{cache="product",result="acquired"} 1`,
		`cache_lock_events_total{cache="stats",result="fallback"} 1`,
		`cache_requests_total{cache="product",result="miss"} 2`,
		`cache_requests_total{cache="product",result="hit"} 1`,
		`cache_requests_total{cache="product",result="error"} 1`,
		`cache_requests_total{cache="stats",result="hit"} 1`,
		`cache_fills_total{cache="product",result="ok"} 1`,
		`cache_fills_total{cache="stats",result="error"} 1`,
		`cache_invalidation_total{cache="product",result="ok"} 1`,
		`cache_invalidation_total{cache="stats",result="ok"} 1`,
		`cache_invalidation_total{cache="product",result="error"} 1`,
		`cache_invalidation_total{cache="stats",result="error"} 1`,
		`redis_client_operations_total{operation="get",result="ok"} 1`,
		`redis_client_operations_total{operation="get",result="miss"} 1`,
		`redis_client_operations_total{operation="get",result="error"} 1`,
		`redis_client_operations_total{operation="set",result="ok"} 1`,
		`redis_client_operations_total{operation="delete",result="error"} 1`,
		`redis_client_operation_duration_seconds_count{operation="get"} 3`,
		`redis_client_operation_duration_seconds_sum{operation="get"} 1`,
		`redis_client_operation_duration_seconds_bucket{operation="get",le="0.25"} 2`,
		`redis_client_operation_duration_seconds_bucket{operation="get",le="0.5"} 3`,
		`redis_client_operation_duration_seconds_count{operation="delete"} 1`,
		`redis_client_operation_duration_seconds_sum{operation="delete"} 0.5`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("metrics response is missing %q", want)
		}
	}
	// An independent registry must not inherit another API instance's counters.
	other := httptest.NewRecorder()
	New().Handler().ServeHTTP(other, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if strings.Contains(other.Body.String(), "cache_requests_total{") || strings.Contains(other.Body.String(), "redis_client_operations_total{") {
		t.Error("new Metrics instance contains cache or Redis observations from another instance")
	}
}
