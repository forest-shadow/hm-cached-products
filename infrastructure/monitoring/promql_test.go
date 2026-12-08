//go:build integration

package monitoring_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestDashboardPromQL checks query semantics against synthetic series without
// starting PostgreSQL, the exporter, Grafana or a Prometheus server.
func TestDashboardPromQL(t *testing.T) {
	for _, fixture := range []string{"postgres-promql.test.json", "cache-promql.test.json"} {
		t.Run(fixture, func(t *testing.T) {
			testDashboardPromQL(t, fixture)
		})
	}
}

func testDashboardPromQL(t *testing.T, fixture string) {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", fixture))
	if err != nil {
		t.Fatal(err)
	}
	var suite struct {
		EvaluationInterval string `json:"evaluation_interval"`
		FuzzyCompare       bool   `json:"fuzzy_compare,omitempty"`
		Tests              []struct {
			Name        string `json:"name"`
			Interval    string `json:"interval"`
			InputSeries []struct {
				Series string `json:"series"`
				Values string `json:"values"`
			} `json:"input_series"`
			Expressions []struct {
				Expr       string `json:"expr"`
				EvalTime   string `json:"eval_time"`
				ExpSamples []struct {
					Labels string  `json:"labels"`
					Value  float64 `json:"value"`
				} `json:"exp_samples"`
			} `json:"promql_expr_test"`
		} `json:"tests"`
	}
	if err := json.Unmarshal(body, &suite); err != nil {
		t.Fatal(err)
	}
	dashboard := loadDashboard(t)
	expressions := make(map[string]string)
	for _, panel := range dashboard.Panels {
		for _, target := range panel.Targets {
			expressions[fmt.Sprintf("panel:%d:%s", panel.ID, target.RefID)] = target.Expr
		}
	}
	checks := 0
	for i := range suite.Tests {
		for j := range suite.Tests[i].Expressions {
			check := &suite.Tests[i].Expressions[j]
			expression, ok := expressions[check.Expr]
			if !ok || expression == "" {
				t.Fatalf("%s: dashboard query %q is missing", suite.Tests[i].Name, check.Expr)
			}
			// Resolve Grafana variables, but always use the current dashboard
			// expression: a copied query would miss regressions in the JSON file.
			check.Expr = strings.NewReplacer("$database", "products", "$__rate_interval", "1m").Replace(expression)
			checks++
		}
	}
	if checks == 0 {
		t.Fatal("PromQL suite has no assertions")
	}
	body, err = json.Marshal(suite) // JSON is also valid YAML for promtool.
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	// The Prometheus image runs as nobody and must be able to read the fixtures.
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "dashboard-promql.test.json")
	if err := os.WriteFile(file, body, 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	var output []byte
	if promtool := os.Getenv("PROMTOOL"); promtool != "" {
		// Allows the same suite to run with a local promtool and no Docker daemon.
		output, err = exec.CommandContext(ctx, promtool, "test", "rules", file).CombinedOutput()
	} else {
		root := repositoryRoot(t)
		config, configErr := dockerCommand(ctx, root, "compose", "-f", filepath.Join(root, "compose.yaml"), "config", "--format", "json")
		if configErr != nil {
			t.Fatal(configErr)
		}
		var source struct {
			Services map[string]struct {
				Image string `json:"image"`
			} `json:"services"`
		}
		if err := json.Unmarshal(config, &source); err != nil {
			t.Fatal(err)
		}
		image := source.Services["prometheus"].Image
		if image == "" {
			t.Fatal("Compose configuration has no Prometheus image")
		}
		output, err = dockerCommand(ctx, root, "run", "--rm", "--network", "none",
			"--mount", "type=bind,source="+dir+",target=/tests,readonly",
			"--entrypoint", "/bin/promtool", image, "test", "rules", "/tests/dashboard-promql.test.json")
	}
	if err != nil {
		t.Fatalf("promtool test rules: %v\n%s", err, output)
	}
	t.Logf("%d PromQL assertions passed across %d scenarios\n%s", checks, len(suite.Tests), output)
}
