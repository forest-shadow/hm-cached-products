package products

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/forest-shadow/hm-cached-products/internal/product"
)

type statsReaderFunc func(context.Context, int64, string, *time.Time) (product.Stats, error)

func (f statsReaderFunc) Stats(ctx context.Context, id int64, window string, cutoff *time.Time) (product.Stats, error) {
	return f(ctx, id, window, cutoff)
}

func TestStatsLoadUsesRequestCancellation(t *testing.T) {
	started := make(chan struct{})
	reader := statsReaderFunc(func(ctx context.Context, _ int64, _ string, _ *time.Time) (product.Stats, error) {
		close(started)
		<-ctx.Done()
		return product.Stats{}, ctx.Err()
	})
	c, cache, _ := ruleFixture(t, reader, Config{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() { _, err := c.Stats(ctx, 3, "24h", nil); result <- err }()
	<-started
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Stats error=%v, want caller cancellation", err)
		}
	case <-time.After(time.Second):
		t.Fatal("statistics source load outlived caller cancellation")
	}
	if len(cache.items) != 0 {
		t.Fatal("canceled statistics load populated Redis")
	}
}

func TestStatsSourceFallbackIsBounded(t *testing.T) {
	reader := statsReaderFunc(func(ctx context.Context, _ int64, _ string, _ *time.Time) (product.Stats, error) {
		<-ctx.Done()
		return product.Stats{}, ctx.Err()
	})
	c, cache, _ := ruleFixture(t, reader, Config{LoadTimeout: time.Millisecond})
	cache.getErr = errors.New("Redis unavailable")
	if _, err := c.Stats(t.Context(), 3, "24h", nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Stats error=%v, want bounded source timeout", err)
	}
	if len(cache.items) != 0 {
		t.Fatal("failed statistics load populated Redis")
	}
}

func TestCachedProductsRejectsWrongStatsWindow(t *testing.T) {
	store := &fakeRepo{item: product.Product{ID: 2, Name: "Tea", Version: 1}}
	wrong, err := json.Marshal(product.Stats{ProductID: 2, Window: "all", ViewCount: 100})
	if err != nil {
		t.Fatalf("marshal wrong cached statistics: %v", err)
	}
	redisFake := &fakeRedis{items: map[string][]byte{"products:product-stats:v1:2:24h": wrong}}
	cachedRepo, err := New(store, store, redisFake, Config{Namespace: "products", TTL: time.Second, StatsTTL: time.Second}, nil)
	if err != nil {
		t.Fatal(err)
	}
	stats, err := cachedRepo.Stats(context.Background(), 2, "24h", nil)
	if err != nil {
		t.Fatalf("Stats() error = %v, want database fallback", err)
	}
	if stats.Window != "24h" || stats.ViewCount != 42 || store.statsCalls != 1 {
		t.Fatalf("Stats() = %+v, database calls = %d; want 24h stats from database", stats, store.statsCalls)
	}
}
