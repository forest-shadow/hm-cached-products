//go:build integration

package singleflight_test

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

type report struct {
	SchemaVersion             int            `json:"schema_version"`
	Started                   time.Time      `json:"started_at_utc"`
	Commit                    string         `json:"commit"`
	Dirty                     *bool          `json:"working_tree_dirty"`
	SourceProblem             string         `json:"source_problem,omitempty"`
	Passed                    bool           `json:"passed"`
	Problem                   string         `json:"problem,omitempty"`
	Clients                   int            `json:"clients_per_cold_wave"`
	Settings                  map[string]any `json:"settings"`
	Modes                     []modeResult   `json:"modes"`
	ResponsesMatchAcrossModes bool           `json:"responses_match_across_modes"`
}

func newReport() report {
	r := report{SchemaVersion: 1, Started: time.Now().UTC(), Settings: map[string]any{
		"api_instances_per_mode": 1,
		"api":                    "in-process HTTP with production adapters",
		"postgres_image":         postgresImage, "redis_image": redisImage,
		"postgres_pool_max_open_connections":   poolSize,
		"sql_barrier":                          "ACCESS EXCLUSIVE on products until all clients miss and expected SQL waits on the lock",
		"barrier_timeout":                      barrierTimeout.String(),
		"source_and_singleflight_load_timeout": loadTimeout.String(),
		"product_and_stats_ttl":                cacheTTL.String(),
		"redis_timeout":                        redisTimeout.String(), "http_timeout": httpTimeout.String(),
		"fixture": "product 3, version 1, two views on fixed UTC days; stats window=all",
		"scope":   "duplicate-work correctness; no latency or throughput measurements",
	}}
	if os.Getenv("SINGLEFLIGHT_TEST_REPORT") == "" {
		return r
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	commit, err := exec.CommandContext(ctx, "git", "rev-parse", "HEAD").Output()
	if err != nil {
		r.SourceProblem = fmt.Sprintf("read commit: %v", err)
		return r
	}
	r.Commit = strings.TrimSpace(string(commit))
	status, err := exec.CommandContext(ctx, "git", "status", "--porcelain", "--untracked-files=normal").Output()
	if err != nil {
		r.SourceProblem = fmt.Sprintf("read working tree: %v", err)
		return r
	}
	dirty := len(status) != 0
	r.Dirty = &dirty
	return r
}

// Relative report paths are relative to the repository, not Go's package cwd.
// Expand {run_id} for automatic per-run reports. Never overwrite another run.
func (r report) write(path string) error {
	runID := fmt.Sprintf("%s_%d", r.Started.Format("20060102T150405.000000000Z"), os.Getpid())
	path = strings.ReplaceAll(path, "{run_id}", runID)
	if !filepath.IsAbs(path) {
		path = filepath.Join("../../..", path)
	}
	body, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(append(body, '\n'))
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(path)
		return fmt.Errorf("write report: write=%v close=%v", writeErr, closeErr)
	}
	return nil
}

type namedSnapshot struct {
	name string
	body []byte
}

// Only an explicitly requested failed-run diagnostic leaves raw metrics in a
// temporary directory. Normal tests and exported reports never write snapshots.
func saveDiagnostics(t *testing.T, snapshots []namedSnapshot) {
	t.Helper()
	dir, err := os.MkdirTemp("", "singleflight-diagnostics-")
	if err != nil {
		t.Logf("create diagnostic directory: %v", err)
		return
	}
	for _, s := range snapshots {
		if err := os.WriteFile(filepath.Join(dir, "metrics-"+s.name+".prom"), s.body, 0o600); err != nil {
			t.Logf("write diagnostic snapshot: %v", err)
		}
	}
	t.Logf("Failed-case metric snapshots: %s (remove after inspection)", dir)
}
