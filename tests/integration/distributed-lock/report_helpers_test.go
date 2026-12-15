//go:build integration

package distributedlock_test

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

type redisCounts struct {
	GetCallerDeadlineErrors float64 `json:"get_caller_deadline_errors"`
	Gets                    float64 `json:"get"`
	Sets                    float64 `json:"set"`
	Acquired                float64 `json:"acquire_acquired"`
	Contended               float64 `json:"acquire_contended"`
	Released                float64 `json:"release_released"`
	Lost                    float64 `json:"release_lost"`
	Errors                  float64 `json:"errors"`
}

type lockCounts struct {
	Acquired      float64 `json:"acquired"`
	Contended     float64 `json:"contended"`
	Fallback      float64 `json:"fallback"`
	Errors        float64 `json:"error"`
	ReleaseErrors float64 `json:"release_error"`
	ReleaseLost   float64 `json:"release_lost"`
}

type counts struct {
	Requests float64     `json:"successful_requests"`
	Misses   float64     `json:"logical_misses"`
	Hits     float64     `json:"logical_hits"`
	SQL      float64     `json:"sql_loads"`
	Fills    float64     `json:"cache_fills"`
	Errors   float64     `json:"error_events"`
	Redis    redisCounts `json:"redis_operations"`
	Lock     lockCounts  `json:"lock_events"`
}

func (c counts) add(b counts) counts {
	c.Requests += b.Requests
	c.Misses += b.Misses
	c.Hits += b.Hits
	c.SQL += b.SQL
	c.Fills += b.Fills
	c.Errors += b.Errors
	c.Redis.Gets += b.Redis.Gets
	c.Redis.Sets += b.Redis.Sets
	c.Redis.Acquired += b.Redis.Acquired
	c.Redis.Contended += b.Redis.Contended
	c.Redis.Released += b.Redis.Released
	c.Redis.Lost += b.Redis.Lost
	c.Redis.Errors += b.Redis.Errors
	c.Redis.GetCallerDeadlineErrors += b.Redis.GetCallerDeadlineErrors
	c.Lock.Acquired += b.Lock.Acquired
	c.Lock.Contended += b.Lock.Contended
	c.Lock.Fallback += b.Lock.Fallback
	c.Lock.Errors += b.Lock.Errors
	c.Lock.ReleaseErrors += b.Lock.ReleaseErrors
	c.Lock.ReleaseLost += b.Lock.ReleaseLost
	return c
}

type instanceResult struct {
	Name           string `json:"api"`
	BlockedQueries int    `json:"blocked_sql_queries"`
	BeforeRelease  counts `json:"before_barrier_release"`
	Cold           counts `json:"cold_wave"`
	Warm           counts `json:"warm_read"`
}

type caseResult struct {
	Scenario        string           `json:"scenario"`
	Kind            string           `json:"kind"`
	Enabled         bool             `json:"distributed_lock"`
	Namespace       string           `json:"namespace"`
	WaitTimeout     string           `json:"wait_timeout"`
	Clients         int              `json:"clients_per_cold_wave"`
	Passed          bool             `json:"passed"`
	Problem         string           `json:"problem,omitempty"`
	OverlapVerified bool             `json:"overlap_verified"`
	ResponsesEqual  bool             `json:"responses_equal"`
	WarmVerified    bool             `json:"warm_verified"`
	Instances       []instanceResult `json:"instances"`
	Cold            counts           `json:"cold_wave"`
	Warm            counts           `json:"warm_reads"`
	Response        json.RawMessage  `json:"-"`
}

type report struct {
	SchemaVersion             int            `json:"schema_version"`
	Started                   time.Time      `json:"started_at_utc"`
	Finished                  time.Time      `json:"finished_at_utc"`
	Commit                    string         `json:"commit"`
	Dirty                     *bool          `json:"working_tree_dirty"`
	SourceProblem             string         `json:"source_problem,omitempty"`
	Passed                    bool           `json:"passed"`
	Problem                   string         `json:"problem,omitempty"`
	Clients                   int            `json:"clients_per_coordinated_wave"`
	Settings                  map[string]any `json:"settings"`
	Cases                     []caseResult   `json:"cases"`
	ResponsesMatchAcrossModes bool           `json:"responses_match_across_modes"`
}

func newReport(export bool) report {
	r := report{SchemaVersion: 1, Started: time.Now().UTC(), Settings: map[string]any{
		"api_instances_per_case": apiInstances,
		"api":                    "three in-process HTTP servers, independent pools, clients, local singleflight groups and registries",
		"singleflight":           true, "postgres_image": postgresImage, "redis_image": redisImage,
		"postgres_pool_max_open_connections_per_api": poolSize,
		"product_and_stats_ttl":                      cacheTTL.String(), "source_and_singleflight_load_timeout": loadTimeout.String(),
		"lease_ttl": leaseTTL.String(), "coordinated_wait_timeout": leaseWait.String(),
		"fallback_wait_timeout": fallbackWait.String(), "poll_interval": pollInterval.String(),
		"release_timeout": redisTimeout.String(), "redis_timeout": redisTimeout.String(),
		"barrier_timeout": barrierTimeout.String(), "http_timeout": httpTimeout.String(),
		"sql_barrier": "ACCESS EXCLUSIVE on products; one leader per API before admitting followers; release only after verified per-API misses and SQL/lease observations",
		"fixture":     "product 3, version 1, two views on fixed UTC days; stats window=all",
		"scope":       "duplicate SQL and fill work under controlled overlap; no latency, throughput or resource benchmark",
	}}
	if !export {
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

// Match singleflight-check's per-run naming and refuse to replace a report.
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

func saveDiagnostics(t *testing.T, snapshots []namedSnapshot) {
	t.Helper()
	dir, err := os.MkdirTemp("", "distributed-lock-diagnostics-")
	if err != nil {
		t.Logf("create diagnostics: %v", err)
		return
	}
	for _, s := range snapshots {
		if err := os.WriteFile(filepath.Join(dir, s.name+".prom"), s.body, 0o600); err != nil {
			t.Logf("write diagnostics: %v", err)
		}
	}
	t.Logf("Failed-case metric snapshots: %s (remove after inspection)", dir)
}
