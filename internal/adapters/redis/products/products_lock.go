package products

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"time"
)

// A source read may populate the cache only when coordination permits it.
type fillPolicy uint8

const (
	fillForbidden fillPolicy = iota
	fillAllowed
)

// loadWithDistributedLock runs inside the process-local singleflight. The
// loadAndMaybeFill callback reads the source and honors the supplied fill policy.
func loadWithDistributedLock[T any](
	r *CachedProducts,
	ctx context.Context,
	key, kind string,
	policy fillPolicy,
	lookup func(context.Context) (T, cacheReadStatus),
	loadAndMaybeFill func(context.Context, fillPolicy) (T, error),
) (T, error) {
	var zero T
	if !r.config.DistributedLock.Enabled {
		return loadAndMaybeFill(ctx, policy)
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}

	fallback := func() (T, error) {
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		r.recordCacheEvent(kind, "lock", "fallback")
		return loadAndMaybeFill(ctx, fillForbidden)
	}
	if policy == fillForbidden {
		return fallback()
	}

	token, err := newLockToken()
	if err != nil {
		r.recordCacheEvent(kind, "lock", "error")
		return fallback()
	}
	lockKey := key + ":lock"
	acquired, err := r.lock.TryAcquire(ctx, lockKey, token, r.config.DistributedLock.LeaseTTL)
	if err != nil {
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		r.recordCacheEvent(kind, "lock", "error")
		return fallback()
	}
	if acquired {
		r.recordCacheEvent(kind, "lock", "acquired")
		defer r.releaseLease(ctx, lockKey, kind, token)

		// Another instance may have filled the cache before we acquired the lease.
		value, status := lookup(ctx)
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		switch status {
		case cacheReadHit:
			return value, nil
		case cacheReadFailed:
			r.recordCacheEvent(kind, "lock", "error")
			return fallback()
		default:
			// Missing or corrupt data may be filled while this instance owns the lease.
			return loadAndMaybeFill(ctx, fillAllowed)
		}
	}

	r.recordCacheEvent(kind, "lock", "contended")
	value, status := waitForCachedValue(r, ctx, lookup)
	// Only the wait budget permits fallback; cancellation of the shared load does not.
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	if status == cacheReadHit {
		return value, nil
	}
	if status == cacheReadFailed {
		r.recordCacheEvent(kind, "lock", "error")
	}
	return fallback()
}

// waitForCachedValue polls until another owner fills Redis, Redis fails, or the
// wait budget expires. A timeout is a miss; the caller checks shared cancellation.
func waitForCachedValue[T any](
	r *CachedProducts,
	ctx context.Context,
	lookup func(context.Context) (T, cacheReadStatus),
) (T, cacheReadStatus) {
	var zero T
	waitCtx, cancel := context.WithTimeout(ctx, r.config.DistributedLock.WaitTimeout)
	defer cancel()
	ticker := time.NewTicker(r.config.DistributedLock.PollInterval)
	defer ticker.Stop()
	for {
		value, status := lookup(waitCtx)
		if waitCtx.Err() != nil {
			return zero, cacheReadMiss
		}
		switch status {
		case cacheReadHit:
			return value, status
		case cacheReadFailed:
			return zero, status
		}
		select {
		case <-waitCtx.Done():
			return zero, cacheReadMiss
		case <-ticker.C:
		}
	}
}

// A cancelled load still gets a short, independent attempt to release its lease.
func (r *CachedProducts) releaseLease(ctx context.Context, key, kind, token string) {
	releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), r.config.DistributedLock.ReleaseTimeout)
	defer cancel()
	removed, err := r.lock.Release(releaseCtx, key, token)
	if err != nil {
		r.recordCacheEvent(kind, "lock", "release_error")
	} else if !removed {
		r.recordCacheEvent(kind, "lock", "release_lost")
	}
}

func newLockToken() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}
