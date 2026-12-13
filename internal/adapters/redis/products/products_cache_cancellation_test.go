package products

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func newCancellationProductCache(t *testing.T, store *concurrentStore, timeout time.Duration, enabled bool, observe Observer) (*CachedProducts, *fakeRedis) {
	t.Helper()
	cache := &fakeRedis{items: map[string][]byte{}}
	repo, err := New(store, store, cache, Config{
		Namespace: "cancel_test", TTL: time.Minute, StatsTTL: time.Minute,
		Singleflight: SingleflightConfig{Enabled: enabled, LoadTimeout: timeout},
	}, observe)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return repo, cache
}

func waitForSignal(t *testing.T, signal <-chan struct{}, description string) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", description)
	}
}

func waitForError(t *testing.T, result <-chan error, description string) error {
	t.Helper()
	select {
	case err := <-result:
		return err
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", description)
		return nil
	}
}

// waitingContext signals when loadWithSingleflight has registered the caller with
// singleflight and reached the select that waits for the shared result.
type waitingContext struct {
	context.Context
	waiting chan struct{}
	once    sync.Once
}

func (c *waitingContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.waiting) })
	return c.Context.Done()
}

func TestCacheLeaderCancellationDoesNotCancelSharedLoad(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var enteredOnce sync.Once
	store := &concurrentStore{getCalls: map[int64]int{}, statsCalls: map[string]int{}}
	store.onGet = func(ctx context.Context, _ int64) error {
		enteredOnce.Do(func() { close(entered) })
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	var initialMisses atomic.Int32
	followerMiss := make(chan struct{})
	repo, cache := newCancellationProductCache(t, store, time.Second, true, func(kind, op, result string) {
		if kind == "product" && op == "get" && result == "miss" && initialMisses.Add(1) == 2 {
			close(followerMiss)
		}
	})

	leaderCtx, cancelLeader := context.WithCancel(context.Background())
	defer cancelLeader()
	leaderResult := make(chan error, 1)
	go func() {
		_, err := repo.Get(leaderCtx, 3)
		leaderResult <- err
	}()
	waitForSignal(t, entered, "leader's PostgreSQL load")
	cancelLeader()
	if err := waitForError(t, leaderResult, "cancelled leader"); !errors.Is(err, context.Canceled) {
		t.Fatalf("leader error = %v, want context.Canceled", err)
	}

	followerResult := make(chan error, 1)
	go func() {
		found, err := repo.Get(context.Background(), 3)
		if err == nil && found.ID != 3 {
			err = errors.New("follower received the wrong product")
		}
		followerResult <- err
	}()
	waitForSignal(t, followerMiss, "follower's initial cache miss")
	close(release)
	if err := waitForError(t, followerResult, "successful follower"); err != nil {
		t.Fatalf("follower error = %v, want nil", err)
	}
	productReads, _ := store.reads()
	if productReads != 1 || cache.writes() != 1 {
		t.Fatalf("PostgreSQL loads = %d, cache fills = %d; want one of each", productReads, cache.writes())
	}
}

func TestCacheFollowerCancellationDoesNotCancelLeader(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var enteredOnce sync.Once
	store := &concurrentStore{getCalls: map[int64]int{}, statsCalls: map[string]int{}}
	store.onGet = func(ctx context.Context, _ int64) error {
		enteredOnce.Do(func() { close(entered) })
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	repo, cache := newCancellationProductCache(t, store, time.Second, true, nil)
	leaderResult := make(chan error, 1)
	go func() {
		_, err := repo.Get(context.Background(), 3)
		leaderResult <- err
	}()
	waitForSignal(t, entered, "leader's PostgreSQL load")

	baseCtx, cancelFollower := context.WithCancel(context.Background())
	followerCtx := &waitingContext{Context: baseCtx, waiting: make(chan struct{})}
	followerResult := make(chan error, 1)
	go func() {
		_, err := repo.Get(followerCtx, 3)
		followerResult <- err
	}()
	waitForSignal(t, followerCtx.waiting, "follower waiting for shared load")
	cancelFollower()
	if err := waitForError(t, followerResult, "cancelled follower"); !errors.Is(err, context.Canceled) {
		t.Fatalf("follower error = %v, want context.Canceled", err)
	}
	close(release)
	if err := waitForError(t, leaderResult, "successful leader"); err != nil {
		t.Fatalf("leader error = %v, want nil", err)
	}
	productReads, _ := store.reads()
	if productReads != 1 || cache.writes() != 1 {
		t.Fatalf("PostgreSQL loads = %d, cache fills = %d; want one of each", productReads, cache.writes())
	}
}

func TestCacheSharedLoadTimeoutReachesAllWaiters(t *testing.T) {
	entered := make(chan struct{})
	followerMiss := make(chan struct{})
	var enteredOnce sync.Once
	var missCount atomic.Int32
	store := &concurrentStore{getCalls: map[int64]int{}, statsCalls: map[string]int{}}
	store.onGet = func(ctx context.Context, _ int64) error {
		enteredOnce.Do(func() { close(entered) })
		<-ctx.Done()
		return ctx.Err()
	}
	repo, cache := newCancellationProductCache(t, store, time.Second, true, func(kind, op, result string) {
		if kind == "product" && op == "get" && result == "miss" && missCount.Add(1) == 2 {
			close(followerMiss)
		}
	})
	leaderResult := make(chan error, 1)
	go func() {
		_, err := repo.Get(context.Background(), 3)
		leaderResult <- err
	}()
	waitForSignal(t, entered, "shared PostgreSQL load")
	followerResult := make(chan error, 1)
	go func() {
		_, err := repo.Get(context.Background(), 3)
		followerResult <- err
	}()
	waitForSignal(t, followerMiss, "follower's initial cache miss")
	if err := waitForError(t, leaderResult, "shared load timeout"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("shared load error = %v, want context.DeadlineExceeded", err)
	}
	if err := waitForError(t, followerResult, "follower's shared timeout"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("follower error = %v, want context.DeadlineExceeded", err)
	}
	productReads, _ := store.reads()
	if productReads != 1 {
		t.Fatalf("PostgreSQL loads = %d, want one shared load", productReads)
	}
	if cache.writes() != 0 {
		t.Fatalf("cache fills = %d after timed out load, want zero", cache.writes())
	}
}

func TestCacheDisabledSingleflightUsesDirectCacheAside(t *testing.T) {
	store := &concurrentStore{getCalls: map[int64]int{}, statsCalls: map[string]int{}}
	repo, cache := newCancellationProductCache(t, store, time.Second, false, nil)
	if _, err := repo.Get(context.Background(), 3); err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	productReads, _ := store.reads()
	if productReads != 1 || cache.writes() != 1 || cache.reads() != 1 {
		t.Fatalf("direct cache-aside: SQL loads=%d cache fills=%d cache reads=%d; want one of each", productReads, cache.writes(), cache.reads())
	}
}

func TestStatsLeaderCancellationPreservesSharedLoad(t *testing.T) {
	store := &concurrentStore{getCalls: map[int64]int{}, statsCalls: map[string]int{}}
	entered := make(chan struct{})
	release := make(chan struct{})
	releaseLoad := sync.OnceFunc(func() { close(release) })
	defer releaseLoad()
	store.onStats = func(ctx context.Context, _ int64, _ string) error {
		close(entered)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	repo, cache := newCancellationProductCache(t, store, time.Second, true, nil)
	leaderCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	leader := make(chan error, 1)
	go func() { _, err := repo.Stats(leaderCtx, 3, "24h", nil); leader <- err }()
	waitForSignal(t, entered, "statistics source load")
	follower := &waitingContext{Context: t.Context(), waiting: make(chan struct{})}
	result := make(chan error, 1)
	go func() { _, err := repo.Stats(follower, 3, "24h", nil); result <- err }()
	waitForSignal(t, follower.waiting, "statistics follower")
	cancel()
	if err := waitForError(t, leader, "cancelled statistics leader"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	releaseLoad()
	if err := waitForError(t, result, "statistics follower result"); err != nil {
		t.Fatal(err)
	}
	_, reads := store.reads()
	if reads != 1 || cache.writes() != 1 {
		t.Fatalf("statistics loads=%d, fills=%d", reads, cache.writes())
	}
}
