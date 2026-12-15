//go:build integration

package distributedlock_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"
)

func TestDistributedLockHTTP(t *testing.T) {
	reportPath := os.Getenv("DISTRIBUTED_LOCK_TEST_REPORT")
	r := newReport(reportPath != "")
	// Registered before dependency and API cleanups: even failed runs are exported
	// after cleanup, and a cleanup failure prevents a successful report.
	if reportPath != "" {
		t.Cleanup(func() {
			r.Finished = time.Now().UTC()
			r.Passed = !t.Failed() && r.ResponsesMatchAcrossModes
			if !r.Passed && r.Problem == "" {
				r.Problem = "comparison incomplete or setup/cleanup failed; see go test output"
			}
			if err := r.write(reportPath); err != nil {
				t.Errorf("export report: %v", err)
			}
		})
	}
	clients := 30
	if value := os.Getenv("DISTRIBUTED_LOCK_TEST_CLIENTS"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < apiInstances || parsed > 300 || parsed%apiInstances != 0 {
			r.Problem = "DISTRIBUTED_LOCK_TEST_CLIENTS must be a multiple of 3 between 3 and 300"
			t.Fatal(r.Problem)
		}
		clients = parsed
	}
	r.Clients = clients
	diagnostics := false
	if value := os.Getenv("DISTRIBUTED_LOCK_TEST_DIAGNOSTICS"); value != "" {
		var err error
		diagnostics, err = strconv.ParseBool(value)
		if err != nil {
			r.Problem = "DISTRIBUTED_LOCK_TEST_DIAGNOSTICS must be a boolean"
			t.Fatal(r.Problem)
		}
	}
	deps, err := startDependencies(t)
	if err != nil {
		r.Problem = err.Error()
		t.Fatal(err)
	}
	baseline := map[string]json.RawMessage{}
	for _, mode := range []struct {
		scenario string
		enabled  bool
		clients  int
		wait     time.Duration
	}{
		{"coordinated", false, clients, leaseWait},
		{"coordinated", true, clients, leaseWait},
		{"wait_timeout", true, apiInstances, fallbackWait},
	} {
		for _, kind := range []string{"product", "stats"} {
			t.Run(fmt.Sprintf("%s/lock=%t/%s", mode.scenario, mode.enabled, kind), func(t *testing.T) {
				namespace := fmt.Sprintf("distributed_check_%d_%d_%s_%t_%s", r.Started.UnixNano(), os.Getpid(), mode.scenario, mode.enabled, kind)
				checked := caseResult{Scenario: mode.scenario, Kind: kind, Enabled: mode.enabled, Namespace: namespace, Clients: mode.clients, WaitTimeout: mode.wait.String()}
				c, err := deps.cluster(t, namespace, mode.enabled, mode.wait, mode.clients/apiInstances)
				if err == nil {
					checked, err = c.check(t, checked, diagnostics)
				}
				if err == nil {
					if !mode.enabled {
						baseline[kind] = checked.Response
					} else if len(baseline[kind]) == 0 || !bytes.Equal(baseline[kind], checked.Response) {
						err = fmt.Errorf("response differs from the control mode or control did not pass")
					}
				}
				if err != nil {
					checked.Passed, checked.Problem = false, err.Error()
					r.Problem = fmt.Sprintf("%s lock=%t %s: %v", mode.scenario, mode.enabled, kind, err)
					t.Error(err)
				}
				r.Cases = append(r.Cases, checked)
				t.Logf("scenario=%s lock=%t kind=%s clients=%d SQL=%.0f fills=%.0f acquired=%.0f contended=%.0f fallback=%.0f",
					mode.scenario, mode.enabled, kind, mode.clients, checked.Cold.SQL, checked.Cold.Fills, checked.Cold.Lock.Acquired, checked.Cold.Lock.Contended, checked.Cold.Lock.Fallback)
			})
		}
	}
	r.ResponsesMatchAcrossModes = !t.Failed() && len(r.Cases) == 6
}

type response struct {
	instance int
	body     []byte
	err      error
}

func (c cluster) check(t *testing.T, initial caseResult, diagnostics bool) (result caseResult, err error) {
	t.Helper()
	result = initial
	scenario, kind, clients := result.Scenario, result.Kind, result.Clients
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	var diagnosticSnapshots []namedSnapshot
	remember := func(stage string, snapshots []snapshot) {
		if !diagnostics {
			return
		}
		for i, s := range snapshots {
			diagnosticSnapshots = append(diagnosticSnapshots, namedSnapshot{fmt.Sprintf("%s-api%d", stage, i), s.raw})
		}
	}
	defer func() {
		if err != nil && diagnostics {
			saveDiagnostics(t, diagnosticSnapshots)
		}
	}()
	path, route := "/products/3", "GET /products/{id}"
	if kind == "stats" {
		path, route = "/products/3/stats?window=all", "GET /products/{id}/stats"
	}
	before, err := c.metrics(ctx)
	if err != nil {
		return result, err
	}
	remember("before", before)
	for i, s := range before {
		result.Instances = append(result.Instances, instanceResult{Name: c.apis[i].name})
		if s.value("cache_requests_total") != 0 {
			return result, fmt.Errorf("API %d cache was already accessed", i)
		}
	}
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	var workers sync.WaitGroup
	defer func() { cancel(); _ = tx.Rollback(); workers.Wait() }()
	for _, query := range []string{
		"SET LOCAL lock_timeout = '3s'", "SET LOCAL idle_in_transaction_session_timeout = '12s'",
		"LOCK TABLE public.products IN ACCESS EXCLUSIVE MODE",
	} {
		if _, err := tx.ExecContext(ctx, query); err != nil {
			return result, err
		}
	}
	responses := make(chan response, clients)
	launch := func(i int) {
		workers.Add(1)
		go func() {
			defer workers.Done()
			body, err := c.apis[i].get(ctx, path)
			responses <- response{instance: i, body: body, err: err}
		}()
	}
	// Establish one local leader on every API before admitting followers. This
	// prevents a fast owner from warming Redis before other instances participate.
	for i := range c.apis {
		launch(i)
	}
	var blocked []int
	var observed []snapshot
	// One deadline covers both leader admission and the full wave; it must leave
	// time for SQL and SET inside the contenders' coordinated wait budget.
	barrierDeadline := time.Now().Add(barrierTimeout)
	await := func(stage string, perAPI int, expectFallback bool) error {
		for {
			observed, err = c.metrics(ctx)
			if err != nil {
				return err
			}
			blocked, err = c.blocked(ctx)
			if err != nil {
				return err
			}
			ready, acquired, contended, fallback := true, 0.0, 0.0, 0.0
			for i, s := range observed {
				v := difference(before[i], s, kind, route)
				result.Instances[i].BeforeRelease, result.Instances[i].BlockedQueries = v, blocked[i]
				// The final poll may race the wait deadline and record get/error.
				// Allow at most one on a fallback contender, then prove its cause
				// with the delegating client's diagnostic once SQL is blocked.
				allowedErrors := 0.0
				if expectFallback && v.Lock.Contended == 1 {
					allowedErrors = 1
				}
				if v.Requests != 0 || v.SQL != 0 || v.Fills != 0 || v.Errors > allowedErrors || v.Redis.Errors != v.Errors || v.Hits != 0 ||
					v.Lock.Errors != 0 || v.Lock.ReleaseErrors != 0 || v.Lock.ReleaseLost != 0 || v.Redis.Lost != 0 {
					return fmt.Errorf("%s: API %d completed work or failed before barrier release: %+v", stage, i, v)
				}
				ready = ready && v.Misses == float64(perAPI)
				ready = ready && v.Errors == v.Redis.GetCallerDeadlineErrors
				acquired += v.Lock.Acquired
				contended += v.Lock.Contended
				fallback += v.Lock.Fallback
				if !result.Enabled || expectFallback {
					ready = ready && blocked[i] == 1
				} else {
					ready = ready && blocked[i] == int(v.Lock.Acquired)
				}
			}
			if len(responses) != 0 {
				return fmt.Errorf("%s: an HTTP request returned before barrier release", stage)
			}
			if result.Enabled {
				ready = ready && acquired == 1 && contended == apiInstances-1
				if expectFallback {
					ready = ready && fallback == apiInstances-1
				} else if fallback != 0 {
					return fmt.Errorf("%s: coordinated wait budget exhausted before barrier release", stage)
				}
			}
			if ready {
				return nil
			}
			if time.Now().After(barrierDeadline) {
				return fmt.Errorf("%s: barrier timed out; per-API observations: %+v", stage, result.Instances)
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(20 * time.Millisecond):
			}
		}
	}
	if err := await("leaders", 1, false); err != nil {
		remember("failed-barrier", observed)
		return result, err
	}
	if scenario == "wait_timeout" {
		if err := await("fallback", 1, true); err != nil {
			remember("failed-barrier", observed)
			return result, err
		}
	} else {
		for i := range c.apis {
			for j := 1; j < clients/apiInstances; j++ {
				launch(i)
			}
		}
		if err := await("full-wave", clients/apiInstances, false); err != nil {
			remember("failed-barrier", observed)
			return result, err
		}
	}
	remember("blocked", observed)
	result.OverlapVerified = true
	if err := tx.Rollback(); err != nil {
		return result, fmt.Errorf("release barrier: %w", err)
	}
	all := make([]response, 0, clients)
	for range clients {
		select {
		case r := <-responses:
			all = append(all, r)
		case <-ctx.Done():
			return result, ctx.Err()
		}
	}
	after, err := c.metrics(ctx)
	if err != nil {
		return result, err
	}
	remember("after", after)
	for i, s := range after {
		if s.value("process_start_time_seconds") != before[i].value("process_start_time_seconds") {
			return result, fmt.Errorf("API %d restarted", i)
		}
		result.Instances[i].Cold = difference(before[i], s, kind, route)
		result.Cold = result.Cold.add(result.Instances[i].Cold)
	}
	for _, r := range all {
		if r.err != nil {
			return result, fmt.Errorf("API %d HTTP: %w", r.instance, r.err)
		}
		if err := validateBody(kind, r.body); err != nil {
			return result, err
		}
		if !bytes.Equal(all[0].body, r.body) {
			return result, fmt.Errorf("responses differ within the wave")
		}
	}
	result.Response, result.ResponsesEqual = all[0].body, true
	for i, instance := range result.Instances {
		v := instance.Cold
		wantSQL, wantFills := 1.0, 1.0
		wantLock := lockCounts{}
		wantRedis := redisCounts{Gets: v.Redis.Gets, Sets: 1}
		if result.Enabled {
			owner := instance.BeforeRelease.Lock.Acquired == 1
			if owner {
				wantLock.Acquired, wantRedis.Acquired, wantRedis.Released = 1, 1, 1
			} else {
				wantSQL, wantFills, wantRedis.Sets = 0, 0, 0
				wantLock.Contended, wantRedis.Contended = 1, 1
				if scenario == "wait_timeout" {
					wantLock.Fallback, wantSQL = 1, 1
					wantRedis.Errors, wantRedis.GetCallerDeadlineErrors = v.Redis.GetCallerDeadlineErrors, v.Redis.GetCallerDeadlineErrors
					if v.Redis.GetCallerDeadlineErrors > 1 {
						return result, fmt.Errorf("API %d has more than one expired poll", i)
					}
				}
			}
		}
		want := counts{Requests: float64(clients / apiInstances), Misses: float64(clients / apiInstances), SQL: wantSQL, Fills: wantFills, Errors: wantRedis.Errors, Redis: wantRedis, Lock: wantLock}
		if v != want || v.Redis.Gets < float64(clients/apiInstances+1) {
			return result, fmt.Errorf("API %d cold counts = %+v, want %+v and initial GETs plus recheck", i, v, want)
		}
	}
	for _, a := range c.apis {
		body, err := a.get(ctx, path)
		if err != nil {
			return result, err
		}
		if !bytes.Equal(result.Response, body) {
			return result, fmt.Errorf("%s warm response differs", a.name)
		}
	}
	warm, err := c.metrics(ctx)
	if err != nil {
		return result, err
	}
	remember("warm", warm)
	for i, s := range warm {
		v := difference(after[i], s, kind, route)
		result.Instances[i].Warm = v
		result.Warm = result.Warm.add(v)
		if want := (counts{Requests: 1, Hits: 1, Redis: redisCounts{Gets: 1}}); v != want {
			return result, fmt.Errorf("API %d warm counts = %+v, want %+v", i, v, want)
		}
	}
	result.WarmVerified, result.Passed = true, true
	return result, nil
}
