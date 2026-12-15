//go:build integration

package monitoring_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestMonitoringIntegration checks that the real monitoring configuration is wired
// correctly. It uses a disposable Compose project without the API or published ports.
func TestMonitoringIntegration(t *testing.T) {
	stack := newMonitoringStack(t)
	stack.mustCompose(t, 2*time.Minute, "up", "-d", "--wait", "--wait-timeout", "120")
	t.Run("APITargets", func(t *testing.T) {
		testAPITargets(t, stack, []string{"api:8080"})
	})
	t.Run("PostgresExporter", func(t *testing.T) {
		testPostgresExporter(t, stack)
	})
	t.Run("Grafana", func(t *testing.T) {
		testGrafana(t, stack)
	})
}

func testPostgresExporter(t *testing.T, stack *monitoringStack) {
	t.Helper()
	stack.mustCompose(t, 15*time.Second, "exec", "-T", "prometheus", "/bin/promtool", "check", "config", "/etc/prometheus/prometheus.yml")
	granted := stack.mustCompose(t, 15*time.Second, "exec", "-T", "postgres", "psql", "-U", "postgres", "-d", "postgres", "-Atc",
		"SELECT pg_has_role('products_monitor', 'pg_read_all_stats', 'MEMBER')")
	if strings.TrimSpace(string(granted)) != "t" {
		t.Fatal("monitoring role is missing pg_read_all_stats")
	}

	// Require actual samples: an accessible endpoint alone does not prove that
	// the collectors work or that Prometheus has scraped their metrics.
	// The exporter connects to postgres; products may have no active sessions.
	for _, expression := range []string{
		`up{job="postgres"} == 1`,
		`pg_up{job="postgres"} == 1`,
		`pg_scrape_collector_success{job="postgres",collector="stat_activity"} == 1`,
		`pg_scrape_collector_success{job="postgres",collector="locks"} == 1`,
		`pg_scrape_collector_success{job="postgres",collector="stat_database"} == 1`,
		`count(pg_scrape_collector_success{job="postgres"}) == 3`,
		`pg_stat_activity_count{job="postgres",datname="postgres"}`,
		`pg_stat_activity_max_tx_duration{job="postgres",datname="postgres"}`,
		`pg_locks_count{job="postgres",datname="postgres"}`,
		`pg_stat_database_deadlocks{job="postgres",datname="postgres"}`,
	} {
		stack.eventually(t, expression, func(ctx context.Context) error {
			result, err := stack.query(ctx, expression)
			if err == nil && len(result) == 0 {
				err = fmt.Errorf("query returned no samples")
			}
			return err
		})
	}

	t.Log("monitoring role, three collectors and real samples in Prometheus verified")
}

func testGrafana(t *testing.T, stack *monitoringStack) {
	t.Helper()
	var response struct {
		Dashboard dashboard `json:"dashboard"`
	}
	stack.eventually(t, "Grafana provisions Product Service dashboard", func(ctx context.Context) error {
		if err := stack.getJSON(ctx, "http://grafana:3000/api/dashboards/uid/product-service", &response); err != nil {
			return err
		}
		if response.Dashboard.UID != "product-service" || len(response.Dashboard.Panels) == 0 {
			return fmt.Errorf("dashboard is missing or has no panels")
		}
		return nil
	})
	// Use the provisioned dashboard's data source and an actual metric. A query
	// sent directly to Prometheus would miss a broken Grafana data source URL.
	target := response.Dashboard.target(t, 17, "B") // PostgreSQL connection status.
	if target.Datasource.UID == "" {
		t.Fatal("PostgreSQL status query has no data source UID")
	}
	address := "http://grafana:3000/api/datasources/proxy/uid/" + url.PathEscape(target.Datasource.UID) + "/api/v1/query"
	stack.eventually(t, "Grafana data source returns pg_up = 1", func(ctx context.Context) error {
		result, err := stack.queryAt(ctx, address, "("+target.Expr+") == 1")
		if err == nil && len(result) != 1 {
			err = fmt.Errorf("expected one successful PostgreSQL connection, got %d samples", len(result))
		}
		return err
	})
	t.Log("dashboard provisioning and real PostgreSQL sample through Grafana data source verified")
}

type monitoringStack struct {
	root string
	args []string
}

func newMonitoringStack(t *testing.T, overlays ...string) *monitoringStack {
	t.Helper()
	// go test runs each package from its source directory.
	root := repositoryRoot(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	// Select the repository file explicitly, ignoring COMPOSE_FILE overrides.
	args := []string{"compose", "-f", filepath.Join(root, "compose.yaml")}
	for _, overlay := range overlays {
		args = append(args, "-f", filepath.Join(root, overlay))
	}
	args = append(args, "config", "--format", "json")
	body, err := dockerCommand(ctx, root, args...)
	if err != nil {
		t.Fatalf("read monitoring configuration (Docker Compose is required): %v", err)
	}
	var source struct {
		Services map[string]map[string]any `json:"services"`
	}
	if err := json.Unmarshal(body, &source); err != nil {
		t.Fatal(err)
	}
	services := make(map[string]map[string]any)
	for _, name := range []string{"postgres", "postgres-monitoring-init", "postgres-metrics", "prometheus", "grafana"} {
		service, ok := source.Services[name]
		if !ok {
			t.Fatalf("Compose configuration is missing service %q", name)
		}
		delete(service, "ports")
		delete(service, "container_name")
		volumes, _ := service["volumes"].([]any)
		for _, raw := range volumes {
			volume := raw.(map[string]any) // Compose emits normalized volume objects.
			if volume["type"] == "volume" {
				delete(volume, "source") // Anonymous volumes cannot reuse dev data.
			}
		}
		services[name] = service
	}
	delete(services["prometheus"], "depends_on") // The API is outside this test.
	services["postgres-monitoring-init"]["environment"].(map[string]any)["POSTGRES_MONITOR_PASSWORD"] = "monitoring_smoke"
	exporterEnv := services["postgres-metrics"]["environment"].(map[string]any)
	exporterEnv["DATA_SOURCE_USER"], exporterEnv["DATA_SOURCE_PASS"] = "products_monitor", "monitoring_smoke"
	body, err = json.Marshal(map[string]any{"services": services, "networks": map[string]any{"default": map[string]any{}}})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "compose.json")
	if err := os.WriteFile(file, body, 0o600); err != nil {
		t.Fatal(err)
	}
	stack := &monitoringStack{root: root, args: []string{
		"compose", "-p", fmt.Sprintf("hm-metrics-smoke-%d-%d", os.Getpid(), time.Now().UnixNano()),
		"--project-directory", root, "-f", file,
	}}
	// Register before startup; use a fresh context because t.Context is canceled
	// before cleanup. t.TempDir removes the config after this cleanup completes.
	t.Cleanup(func() {
		if t.Failed() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			logs, _ := stack.compose(ctx, "logs", "--tail=30")
			cancel()
			t.Logf("monitoring logs:\n%s", logs)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		if _, err := stack.compose(ctx, "down", "--volumes", "--remove-orphans", "--timeout", "5"); err != nil {
			t.Errorf("remove monitoring test containers and volumes: %v", err)
		}
	})
	return stack
}

func dockerCommand(ctx context.Context, root string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Dir = root
	cmd.WaitDelay = time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	body, err := cmd.Output()
	if err != nil {
		return body, fmt.Errorf("docker %s: %w\n%s", strings.Join(args, " "), err, stderr.String())
	}
	return body, nil
}

func (s *monitoringStack) compose(ctx context.Context, args ...string) ([]byte, error) {
	return dockerCommand(ctx, s.root, append(append([]string{}, s.args...), args...)...)
}

func (s *monitoringStack) mustCompose(t *testing.T, timeout time.Duration, args ...string) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	body, err := s.compose(ctx, args...)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func (s *monitoringStack) getJSON(ctx context.Context, address string, target any) error {
	body, err := s.compose(ctx, "exec", "-T", "postgres-metrics", "wget", "-T", "5", "-qO-", address)
	if err != nil {
		return err
	}
	return json.Unmarshal(body, target)
}

func (s *monitoringStack) query(ctx context.Context, expression string) ([]json.RawMessage, error) {
	return s.queryAt(ctx, "http://prometheus:9090/api/v1/query", expression)
}

func (s *monitoringStack) queryAt(ctx context.Context, address, expression string) ([]json.RawMessage, error) {
	var response struct {
		Status string `json:"status"`
		Error  string `json:"error"`
		Data   struct {
			Result []json.RawMessage `json:"result"`
		} `json:"data"`
	}
	err := s.getJSON(ctx, address+"?"+url.Values{"query": {expression}}.Encode(), &response)
	if err == nil && response.Status != "success" {
		err = fmt.Errorf("PromQL %q: status %q: %s", expression, response.Status, response.Error)
	}
	return response.Data.Result, err
}

func (s *monitoringStack) eventually(t *testing.T, description string, check func(context.Context) error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	var lastErr error
	for {
		attempt, cancelAttempt := context.WithTimeout(ctx, 10*time.Second)
		lastErr = check(attempt)
		cancelAttempt()
		if lastErr == nil {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("%s: %v (last observation: %v)", description, ctx.Err(), lastErr)
		case <-time.After(500 * time.Millisecond):
		}
	}
}
