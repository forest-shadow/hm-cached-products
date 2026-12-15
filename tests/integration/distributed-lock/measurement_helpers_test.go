//go:build integration

package distributedlock_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"
)

type snapshot struct {
	raw                     []byte
	families                map[string]*dto.MetricFamily
	getCallerDeadlineErrors float64
}

func difference(before, after snapshot, kind, route string) counts {
	delta := func(name string, labels ...string) float64 {
		return after.value(name, labels...) - before.value(name, labels...)
	}
	sqlOperation := "get_product"
	if kind == "stats" {
		sqlOperation = "get_product_stats"
	}
	return counts{
		Requests: delta("http_requests_total", "route", route, "status", "200"),
		Misses:   delta("cache_requests_total", "cache", kind, "result", "miss"),
		Hits:     delta("cache_requests_total", "cache", kind, "result", "hit"),
		SQL:      delta("postgres_queries_total", "operation", sqlOperation),
		Fills:    delta("cache_fills_total", "cache", kind),
		Errors: delta("cache_requests_total", "result", "error") + delta("cache_fills_total", "result", "error") +
			delta("postgres_queries_total", "result", "error") + delta("redis_client_operations_total", "result", "error"),
		Redis: redisCounts{
			GetCallerDeadlineErrors: after.getCallerDeadlineErrors - before.getCallerDeadlineErrors,
			Gets:                    delta("redis_client_operations_total", "operation", "get"),
			Sets:                    delta("redis_client_operations_total", "operation", "set"),
			Acquired:                delta("redis_client_operations_total", "operation", "acquire", "result", "acquired"),
			Contended:               delta("redis_client_operations_total", "operation", "acquire", "result", "contended"),
			Released:                delta("redis_client_operations_total", "operation", "release", "result", "released"),
			Lost:                    delta("redis_client_operations_total", "operation", "release", "result", "lost"),
			Errors:                  delta("redis_client_operations_total", "result", "error"),
		},
		Lock: lockCounts{
			Acquired:      delta("cache_lock_events_total", "cache", kind, "result", "acquired"),
			Contended:     delta("cache_lock_events_total", "cache", kind, "result", "contended"),
			Fallback:      delta("cache_lock_events_total", "cache", kind, "result", "fallback"),
			Errors:        delta("cache_lock_events_total", "cache", kind, "result", "error"),
			ReleaseErrors: delta("cache_lock_events_total", "cache", kind, "result", "release_error"),
			ReleaseLost:   delta("cache_lock_events_total", "cache", kind, "result", "release_lost"),
		},
	}
}

func (c cluster) metrics(ctx context.Context) ([]snapshot, error) {
	snapshots := make([]snapshot, len(c.apis))
	for i, a := range c.apis {
		s, err := a.metrics(ctx)
		if err != nil {
			return nil, fmt.Errorf("%s metrics: %w", a.name, err)
		}
		snapshots[i] = s
	}
	return snapshots, nil
}

func (s snapshot) value(name string, labels ...string) float64 {
	var total float64
	for _, metric := range s.families[name].GetMetric() {
		matches := true
		for i := 0; i < len(labels); i += 2 {
			found := false
			for _, label := range metric.GetLabel() {
				if label.GetName() == labels[i] && label.GetValue() == labels[i+1] {
					found = true
				}
			}
			matches = matches && found
		}
		if matches {
			total += metric.GetCounter().GetValue() + metric.GetGauge().GetValue()
		}
	}
	return total
}

func (f api) get(ctx context.Context, path string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, f.url+path, nil)
	if err != nil {
		return nil, err
	}
	response, err := f.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s returned HTTP %d: %s", path, response.StatusCode, body)
	}
	return body, nil
}

func (f api) metrics(ctx context.Context) (snapshot, error) {
	body, err := f.get(ctx, "/metrics")
	if err != nil {
		return snapshot{}, err
	}
	parser := expfmt.NewTextParser(model.LegacyValidation)
	families, err := parser.TextToMetricFamilies(bytes.NewReader(body))
	if err != nil {
		return snapshot{}, err
	}
	if families["process_start_time_seconds"] == nil || families["postgres_pool_max_open_connections"] == nil {
		return snapshot{}, fmt.Errorf("API metrics are missing process or pool information")
	}
	return snapshot{raw: body, families: families, getCallerDeadlineErrors: float64(f.cache.getCallerDeadlineErrors.Load())}, nil
}

func validateBody(kind string, body []byte) error {
	expected := `{"id":3,"name":"Distributed lock fixture","price":3990,"version":1,"updated_at":"2026-01-01T00:00:00Z"}`
	if kind == "stats" {
		expected = `{"product_id":3,"window":"all","view_count":2,"unique_view_days":2,"views_since_update":2,"first_viewed_at":"2026-01-02T00:00:00Z","last_viewed_at":"2026-01-03T00:00:00Z"}`
	}
	var actual, want map[string]any
	if err := json.Unmarshal(body, &actual); err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(expected), &want); err != nil {
		return err
	}
	// PostgreSQL may decode timestamptz in the host's local zone. Compare
	// the represented instants, without requiring a particular RFC3339 offset.
	for _, field := range []string{"updated_at", "first_viewed_at", "last_viewed_at"} {
		if value, ok := actual[field]; ok {
			text, ok := value.(string)
			if !ok {
				return fmt.Errorf("%s is not a timestamp: %v", field, value)
			}
			instant, err := time.Parse(time.RFC3339Nano, text)
			if err != nil {
				return fmt.Errorf("%s: %w", field, err)
			}
			actual[field] = instant.UTC().Format(time.RFC3339Nano)
		}
	}
	actualJSON, _ := json.Marshal(actual)
	expectedJSON, _ := json.Marshal(want)
	if !bytes.Equal(actualJSON, expectedJSON) {
		return fmt.Errorf("%s response = %s, want fixture %s", kind, body, expected)
	}
	return nil
}
