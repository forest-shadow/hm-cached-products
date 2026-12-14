//go:build integration

package singleflight_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"
)

type snapshot struct {
	raw      []byte
	families map[string]*dto.MetricFamily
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

type counts struct {
	Requests  float64 `json:"successful_requests"`
	Misses    float64 `json:"logical_misses"`
	Hits      float64 `json:"logical_hits"`
	SQL       float64 `json:"sql_loads"`
	Fills     float64 `json:"cache_fills"`
	RedisGets float64 `json:"-"`
	RedisSets float64 `json:"-"`
	Errors    float64 `json:"error_events"`
}

func difference(before, after snapshot, kind, route string) counts {
	delta := func(name string, labels ...string) float64 {
		return after.value(name, labels...) - before.value(name, labels...)
	}
	return counts{
		Requests:  delta("http_requests_total", "route", route, "status", "200"),
		Misses:    delta("cache_requests_total", "cache", kind, "result", "miss"),
		Hits:      delta("cache_requests_total", "cache", kind, "result", "hit"),
		SQL:       delta("postgres_queries_total"),
		Fills:     delta("cache_fills_total"),
		RedisGets: delta("redis_client_operations_total", "operation", "get"),
		RedisSets: delta("redis_client_operations_total", "operation", "set"),
		Errors: delta("cache_requests_total", "result", "error") +
			delta("cache_fills_total", "result", "error") +
			delta("redis_client_operations_total", "result", "error") +
			delta("postgres_queries_total", "result", "error"),
	}
}

type caseResult struct {
	Kind            string          `json:"kind"`
	Passed          bool            `json:"passed"`
	Problem         string          `json:"problem,omitempty"`
	BlockedQueries  int             `json:"blocked_sql_queries"`
	OverlapVerified bool            `json:"overlap_verified"`
	Cold            counts          `json:"cold_wave"`
	Warm            counts          `json:"warm_read"`
	ResponsesEqual  bool            `json:"responses_equal"`
	WarmVerified    bool            `json:"warm_verified"`
	Response        json.RawMessage `json:"-"`
}

type modeResult struct {
	Enabled bool         `json:"singleflight"`
	Cases   []caseResult `json:"cases"`
}

type fixture struct {
	client      *http.Client
	db          *sql.DB
	url         string
	clients     int
	enabled     bool
	t           *testing.T
	diagnostics bool
}

func TestSingleflightHTTP(t *testing.T) {
	reportPath := os.Getenv("SINGLEFLIGHT_TEST_REPORT")
	if reportPath == "" {
		reportPath = "artifacts/singleflight-check/{run_id}/result.json"
	}
	report := newReport()
	// Registered first: export after server, pool and container cleanups, including failures.
	t.Cleanup(func() {
		report.Passed = !t.Failed() && report.ResponsesMatchAcrossModes
		if !report.Passed && report.Problem == "" {
			report.Problem = "complete comparison was not executed"
			if t.Failed() {
				report.Problem = "setup or cleanup failed; see go test output"
			}
		}
		if err := report.write(reportPath); err != nil {
			t.Errorf("export report: %v", err)
		}
	})
	clients := 100
	if value := os.Getenv("SINGLEFLIGHT_TEST_CLIENTS"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 2 || parsed > 200 {
			report.Problem = "SINGLEFLIGHT_TEST_CLIENTS must be between 2 and 200"
			t.Fatal(report.Problem)
		}
		clients = parsed
	}
	report.Clients = clients
	diagnostics := false
	if value := os.Getenv("SINGLEFLIGHT_TEST_DIAGNOSTICS"); value != "" {
		var err error
		diagnostics, err = strconv.ParseBool(value)
		if err != nil {
			report.Problem = "SINGLEFLIGHT_TEST_DIAGNOSTICS must be a boolean"
			t.Fatal(report.Problem)
		}
	}
	deps, err := startDependencies(t)
	if err != nil {
		report.Problem = err.Error()
		t.Fatal(err)
	}
	var baseline []caseResult
	for _, enabled := range []bool{false, true} {
		mode := modeResult{Enabled: enabled}
		t.Run(fmt.Sprintf("singleflight=%t", enabled), func(t *testing.T) {
			f, err := deps.api(t, clients, enabled, diagnostics)
			if err != nil {
				report.Problem = err.Error()
				t.Fatal(err)
			}
			for i, kind := range []string{"product", "stats"} {
				t.Run(kind, func(t *testing.T) {
					f.t = t
					checked, err := f.check(t.Context(), kind)
					if err == nil && enabled {
						if len(baseline) != 2 || !baseline[i].Passed || !bytes.Equal(baseline[i].Response, checked.Response) {
							err = fmt.Errorf("%s response differs between modes or control did not pass", kind)
						}
					}
					if err != nil {
						checked.Passed = false
						checked.Problem = err.Error()
						report.Problem = fmt.Sprintf("singleflight=%t %s: %v", enabled, kind, err)
						t.Error(err)
					}
					mode.Cases = append(mode.Cases, checked)
				})
			}
		})
		report.Modes = append(report.Modes, mode)
		if !enabled {
			baseline = mode.Cases
		}
	}
	if !t.Failed() && len(report.Modes) == 2 && len(report.Modes[0].Cases) == 2 && len(report.Modes[1].Cases) == 2 {
		report.ResponsesMatchAcrossModes = !t.Failed()
		t.Log("read     clients  SQL off/on  fills off/on")
		for i, kind := range []string{"product", "stats"} {
			off, on := report.Modes[0].Cases[i], report.Modes[1].Cases[i]
			t.Logf("%-8s %-8d %.0f/%.0f       %.0f/%.0f", kind, clients, off.Cold.SQL, on.Cold.SQL, off.Cold.Fills, on.Cold.Fills)
		}
	}
}

// check holds an exclusive table lock until every caller has missed the cache
// and the expected source queries are waiting. This makes overlap observable.
func (f fixture) check(parent context.Context, kind string) (result caseResult, err error) {
	result.Kind = kind
	ctx, cancel := context.WithTimeout(parent, 25*time.Second)
	defer cancel()
	var snapshots []namedSnapshot
	defer func() {
		if err != nil {
			f.t.Logf("singleflight=%t kind=%s clients=%d blocked=%d cold=%+v warm=%+v: %v", f.enabled, kind, f.clients, result.BlockedQueries, result.Cold, result.Warm, err)
			if f.diagnostics {
				saveDiagnostics(f.t, snapshots)
			}
		}
	}()
	path, route := "/products/3", "GET /products/{id}"
	if kind == "stats" {
		// The all-time window keeps responses independent of seed age.
		path, route = "/products/3/stats?window=all", "GET /products/{id}/stats"
	}
	before, err := f.metrics(ctx)
	if err != nil {
		return result, err
	}
	snapshots = append(snapshots, namedSnapshot{"before", before.raw})
	if before.value("cache_requests_total", "cache", kind) != 0 {
		return result, fmt.Errorf("%s cache is not cold; use a fresh namespace", kind)
	}
	tx, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	var workers sync.WaitGroup
	defer func() {
		cancel()
		_ = tx.Rollback()
		workers.Wait()
	}()
	for _, query := range []string{
		"SET LOCAL lock_timeout = '3s'",
		"SET LOCAL idle_in_transaction_session_timeout = '12s'",
		"LOCK TABLE public.products IN ACCESS EXCLUSIVE MODE",
	} {
		if _, err := tx.ExecContext(ctx, query); err != nil {
			return result, err
		}
	}
	type response struct {
		Body json.RawMessage
		Err  string
	}
	responses := make(chan response, f.clients)
	start := make(chan struct{})
	for range f.clients {
		workers.Add(1)
		go func() {
			defer workers.Done()
			<-start
			body, err := f.get(ctx, path)
			r := response{Body: body}
			if err != nil {
				r.Err = err.Error()
			}
			responses <- r
		}()
	}
	close(start)
	expectedSQL := float64(f.clients)
	expectedBlocked := min(f.clients, int(before.value("postgres_pool_max_open_connections")))
	if f.enabled {
		expectedSQL, expectedBlocked = 1, 1
	}
	deadline := time.Now().Add(barrierTimeout)
	var blocked snapshot
	snapshots = append(snapshots, namedSnapshot{"blocked", nil})
	blockedIndex := len(snapshots) - 1
	for {
		blocked, err = f.metrics(ctx)
		if err != nil {
			return result, err
		}
		snapshots[blockedIndex].body = blocked.raw
		counts := difference(before, blocked, kind, route)
		if len(responses) != 0 || counts.Errors != 0 || counts.Hits != 0 || counts.SQL != 0 || counts.Fills != 0 {
			return result, fmt.Errorf("requests completed or failed before barrier release: %+v", counts)
		}
		if counts.Misses == float64(f.clients) {
			err = f.db.QueryRowContext(ctx, `SELECT count(*) FROM pg_stat_activity
				WHERE datname = current_database() AND application_name = 'singleflight_check_api'
				AND wait_event_type = 'Lock'`).Scan(&result.BlockedQueries)
			if err != nil {
				return result, err
			}
			if expectedBlocked > 0 && result.BlockedQueries == expectedBlocked {
				break
			}
		}
		if time.Now().After(deadline) {
			return result, fmt.Errorf("barrier timed out: misses=%.0f/%d, blocked SQL=%d/%d", counts.Misses, f.clients, result.BlockedQueries, expectedBlocked)
		}
		select {
		case <-ctx.Done():
			return result, ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
	result.OverlapVerified = true
	if err := tx.Rollback(); err != nil {
		return result, fmt.Errorf("release barrier: %w", err)
	}
	var all []response
	for range f.clients {
		select {
		case r := <-responses:
			all = append(all, r)
		case <-ctx.Done():
			return result, ctx.Err()
		}
	}
	after, err := f.metrics(ctx)
	if err != nil {
		return result, err
	}
	snapshots = append(snapshots, namedSnapshot{"after", after.raw})
	if before.value("process_start_time_seconds") != after.value("process_start_time_seconds") {
		return result, fmt.Errorf("API restarted during the wave")
	}
	result.Cold = difference(before, after, kind, route)
	for _, r := range all {
		if r.Err != "" {
			return result, fmt.Errorf("HTTP request: %s", r.Err)
		}
		if err := validateBody(kind, r.Body); err != nil {
			return result, err
		}
		if !bytes.Equal(all[0].Body, r.Body) {
			return result, fmt.Errorf("%s responses differ within the shared wave", kind)
		}
	}
	result.Response = all[0].Body
	want := counts{Requests: float64(f.clients), Misses: float64(f.clients), SQL: expectedSQL,
		Fills: expectedSQL, RedisGets: float64(f.clients), RedisSets: expectedSQL}
	if f.enabled {
		// A caller can pause after its miss and join after the first flight ends.
		// Its recheck may add a Redis hit, but must not add another SQL or fill.
		if result.Cold.RedisGets < float64(f.clients+1) || result.Cold.RedisGets > float64(2*f.clients) {
			return result, fmt.Errorf("Redis GET count %.0f is outside the expected recheck range", result.Cold.RedisGets)
		}
		want.RedisGets = result.Cold.RedisGets
	}
	if result.Cold != want {
		return result, fmt.Errorf("cold wave counts = %+v, want %+v", result.Cold, want)
	}
	warmBody, err := f.get(ctx, path)
	if err != nil {
		return result, err
	}
	if !bytes.Equal(result.Response, warmBody) {
		return result, fmt.Errorf("warm read differs from the source result")
	}
	warm, err := f.metrics(ctx)
	if err != nil {
		return result, err
	}
	snapshots = append(snapshots, namedSnapshot{"warm", warm.raw})
	result.Warm = difference(after, warm, kind, route)
	if want := (counts{Requests: 1, Hits: 1, RedisGets: 1}); result.Warm != want {
		return result, fmt.Errorf("warm read counts = %+v, want %+v", result.Warm, want)
	}
	result.ResponsesEqual = true
	result.WarmVerified = true
	result.Passed = true
	return result, nil
}

func (f fixture) get(ctx context.Context, path string) ([]byte, error) {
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

func (f fixture) metrics(ctx context.Context) (snapshot, error) {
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
	return snapshot{raw: body, families: families}, nil
}

func validateBody(kind string, body []byte) error {
	expected := `{"id":3,"name":"Singleflight fixture","price":3990,"version":1,"updated_at":"2026-01-01T00:00:00Z"}`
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
