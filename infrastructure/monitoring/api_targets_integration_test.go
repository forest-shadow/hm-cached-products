//go:build integration

package monitoring_test

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"
)

// Verify the actual Compose override selects the three-target discovery file,
// using disposable monitoring services without API processes or published ports.
func TestDistributedLockTargetDiscovery(t *testing.T) {
	stack := newMonitoringStack(t, "infrastructure/compose/distributed-lock.yaml")
	// An extends reference to the overlay's api fragment inherits only its image.
	// Require the root API environment as well, before checking scrape discovery.
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	body, err := dockerCommand(ctx, stack.root, "compose", "-f", filepath.Join(stack.root, "compose.yaml"),
		"-f", filepath.Join(stack.root, "infrastructure/compose/distributed-lock.yaml"), "config", "--format", "json")
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Services map[string]struct {
			Image       string            `json:"image"`
			Environment map[string]string `json:"environment"`
		} `json:"services"`
	}
	if err := json.Unmarshal(body, &config); err != nil {
		t.Fatal(err)
	}
	api := config.Services["api"]
	if api.Image == "" || len(api.Environment) == 0 {
		t.Fatal("root API image or environment is missing")
	}
	for _, name := range []string{"api-2", "api-3"} {
		other := config.Services[name]
		if other.Image != api.Image || !reflect.DeepEqual(other.Environment, api.Environment) {
			t.Fatalf("%s must inherit the same image and complete environment as api", name)
		}
	}
	stack.mustCompose(t, 2*time.Minute, "up", "-d", "--wait", "--wait-timeout", "120")
	stack.mustCompose(t, 15*time.Second, "exec", "-T", "prometheus", "/bin/promtool", "check", "config", "/etc/prometheus/prometheus.yml")
	testAPITargets(t, stack, []string{"api-2:8080", "api-3:8080", "api:8080"})
}

func testAPITargets(t *testing.T, stack *monitoringStack, expected []string) {
	t.Helper()
	stack.eventually(t, "API targets discovered from the mounted file", func(ctx context.Context) error {
		var response struct {
			Status string `json:"status"`
			Data   struct {
				Targets []struct {
					Labels map[string]string `json:"labels"`
					URL    string            `json:"scrapeUrl"`
				} `json:"activeTargets"`
			} `json:"data"`
		}
		if err := stack.getJSON(ctx, "http://prometheus:9090/api/v1/targets", &response); err != nil {
			return err
		}
		if response.Status != "success" {
			return fmt.Errorf("targets API status: %q", response.Status)
		}
		var actual []string
		for _, target := range response.Data.Targets {
			if target.Labels["job"] != "api" {
				continue
			}
			instance := target.Labels["instance"]
			if want := "http://" + instance + "/metrics"; target.URL != want {
				return fmt.Errorf("API %q scrape URL = %q, want %q", instance, target.URL, want)
			}
			actual = append(actual, instance)
		}
		slices.Sort(actual)
		if !slices.Equal(actual, expected) {
			return fmt.Errorf("discovered API instances = %v, want %v", actual, expected)
		}
		return nil
	})
	// APIs are intentionally absent: DOWN is expected here. The load experiment
	// separately requires all three real targets to be UP before sending traffic.
	t.Logf("file discovery selected API targets: %v", expected)
}
