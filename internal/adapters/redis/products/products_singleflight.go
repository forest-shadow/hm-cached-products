package products

import (
	"context"
	"fmt"
)

// loadWithSingleflight shares one load and its result or error among callers
// with the same key when singleflight is enabled. The shared load has its own
// timeout; each caller may cancel its wait without stopping work for the others.
// Without singleflight, work runs directly with caller cancellation and a
// Config.LoadTimeout limit.
//
// load is the function supplied by Get or Stats to produce a value of type T.
// It receives the load context created here and must use it for all I/O.
// Its work includes the optional Redis recheck, source read, and cache fill;
// any fill attempt must finish before load returns. With singleflight enabled,
// only the first caller's load function runs for an in-progress key; the others
// wait for its returned value or error instead of running their own functions.
func loadWithSingleflight[T any](
	r *CachedProducts,
	ctx context.Context,
	key string,
	load func(context.Context) (T, error),
) (T, error) {
	const op = "products.loadWithSingleflight"

	var zero T
	if err := ctx.Err(); err != nil {
		return zero, fmt.Errorf("%s: %w", op, err)
	}
	if !r.config.Singleflight.Enabled {
		loadCtx, cancel := context.WithTimeout(ctx, r.config.LoadTimeout)
		defer cancel()
		loaded, err := load(loadCtx)
		if err != nil {
			return zero, fmt.Errorf("%s: %w", op, err)
		}
		return loaded, nil
	}

	resultCh := r.loads.DoChan(key, func() (any, error) {
		// Preserve the first caller's context values, but replace its cancellation
		// and deadline with an independent timeout for the shared load.
		loadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), r.config.Singleflight.LoadTimeout)
		defer cancel()
		return load(loadCtx)
	})

	select {
	case result := <-resultCh:
		// The result and cancellation may arrive together; check cancellation again.
		if err := ctx.Err(); err != nil {
			return zero, fmt.Errorf("%s: %w", op, err)
		}
		if result.Err != nil {
			return zero, fmt.Errorf("%s: %w", op, result.Err)
		}
		return result.Val.(T), nil
	case <-ctx.Done():
		return zero, fmt.Errorf("%s: %w", op, ctx.Err())
	}
}
