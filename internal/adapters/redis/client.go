// Package redis provides bounded Redis operations.
package redis

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

var ErrNotFound = errors.New("cache key not found")

// Client bounds every Redis operation independently of the database timeout.
type Client struct {
	redis   *redis.Client
	timeout time.Duration
	observe OperationObserver
}

// OperationObserver receives one bounded result for each attempted Redis command.
type OperationObserver func(operation, result string, duration time.Duration)

func NewClient(addr string, timeout time.Duration, observe OperationObserver) (*Client, error) {
	const op = "redis.NewClient"

	if addr == "" {
		return nil, fmt.Errorf("%s: address is required", op)
	}
	if timeout <= 0 {
		return nil, fmt.Errorf("%s: timeout must be positive", op)
	}

	return &Client{
			redis: redis.NewClient(&redis.Options{
				Addr:                  addr,
				DialTimeout:           timeout,
				ReadTimeout:           timeout,
				WriteTimeout:          timeout,
				ContextTimeoutEnabled: true,
				MaxRetries:            -1,
			}),
			timeout: timeout,
			observe: observe,
		},
		nil
}

func (c *Client) observeOperation(operation, outcome string, started time.Time) {
	if c.observe != nil {
		c.observe(operation, outcome, time.Since(started))
	}
}

func (c *Client) Close() error {
	const op = "redis.Client.Close"
	if err := c.redis.Close(); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

func (c *Client) Get(ctx context.Context, key string) ([]byte, error) {
	const op = "redis.Client.Get"
	started, outcome := time.Now(), "error"
	defer func() { c.observeOperation("get", outcome, started) }()

	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	value, err := c.redis.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		outcome = "miss"
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	outcome = "ok"

	return value, nil
}

func (c *Client) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	const op = "redis.Client.Set"
	started, outcome := time.Now(), "error"
	defer func() { c.observeOperation("set", outcome, started) }()

	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	if err := c.redis.Set(ctx, key, value, ttl).Err(); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	outcome = "ok"

	return nil
}

func (c *Client) Delete(ctx context.Context, keys ...string) error {
	const op = "redis.Client.Delete"
	started, outcome := time.Now(), "error"
	defer func() { c.observeOperation("delete", outcome, started) }()

	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	if err := c.redis.Del(ctx, keys...).Err(); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	outcome = "ok"

	return nil
}

// TryAcquire obtains a short lease only when no other process owns the key.
func (c *Client) TryAcquire(ctx context.Context, key, token string, lease time.Duration) (bool, error) {
	const op = "redis.Client.TryAcquire"

	if key == "" || token == "" || lease <= 0 {
		return false, fmt.Errorf("%s: key and token must be non-empty and lease must be positive", op)
	}

	started, outcome := time.Now(), "error"
	defer func() { c.observeOperation("acquire", outcome, started) }()
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	acquired, err := c.redis.SetNX(ctx, key, token, lease).Result()
	if err != nil {
		return false, fmt.Errorf("%s: %w", op, err)
	}
	if acquired {
		outcome = "acquired"
	} else {
		outcome = "contended"
	}
	return acquired, nil
}

// Compare the owner token and remove the lease in one atomic operation.
var releaseLeaseScript = redis.NewScript(`
if redis.call("GET", KEYS[1]) == ARGV[1] then
    return redis.call("DEL", KEYS[1])
end
return 0`)

// Release removes only the lease still owned by token. A false result means
// the lease expired or another process has since acquired it.
func (c *Client) Release(ctx context.Context, key, token string) (bool, error) {
	const op = "redis.Client.Release"
	if key == "" || token == "" {
		return false, fmt.Errorf("%s: key and token must be non-empty", op)
	}
	
	started, outcome := time.Now(), "error"
	defer func() { c.observeOperation("release", outcome, started) }()
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	removed, err := releaseLeaseScript.Run(ctx, c.redis, []string{key}, token).Int()
	if err != nil {
		return false, fmt.Errorf("%s: %w", op, err)
	}
	if removed == 1 {
		outcome = "released"
	} else {
		outcome = "lost"
	}
	return removed == 1, nil
}
