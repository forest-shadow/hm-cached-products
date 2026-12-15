package config

import (
	"errors"
	"time"
)

type RedisCacheConfig struct {
	Addr            string                `mapstructure:"addr"`
	Namespace       string                `mapstructure:"namespace"`
	TTL             time.Duration         `mapstructure:"ttl"`
	StatsTTL        time.Duration         `mapstructure:"stats_ttl"`
	Timeout         time.Duration         `mapstructure:"timeout"`
	Singleflight    SingleflightConfig    `mapstructure:"singleflight"`
	DistributedLock DistributedLockConfig `mapstructure:"distributed_lock"`
}

type DistributedLockConfig struct {
	Enabled      bool          `mapstructure:"enabled"`
	LeaseTTL     time.Duration `mapstructure:"lease_ttl"`
	WaitTimeout  time.Duration `mapstructure:"wait_timeout"`
	PollInterval time.Duration `mapstructure:"poll_interval"`
}

type SingleflightConfig struct {
	Enabled     bool          `mapstructure:"enabled"`
	LoadTimeout time.Duration `mapstructure:"load_timeout"`
}

func (c RedisCacheConfig) Validate() error {
	if c.TTL <= 0 {
		return errors.New("redis.ttl must be positive")
	}
	if c.StatsTTL <= 0 {
		return errors.New("redis.stats_ttl must be positive")
	}
	if c.Timeout <= 0 {
		return errors.New("redis.timeout must be positive")
	}
	if c.Singleflight.LoadTimeout <= 0 {
		return errors.New("redis.singleflight.load_timeout must be positive")
	}
	if c.Addr != "" && c.Namespace == "" {
		return errors.New("redis.namespace is required when redis.addr is set")
	}
	if c.DistributedLock.Enabled {
		switch {
		case c.Addr == "":
			return errors.New("redis.distributed_lock requires redis.addr")
		case !c.Singleflight.Enabled:
			return errors.New("redis.distributed_lock requires redis.singleflight.enabled")
		case c.DistributedLock.LeaseTTL <= c.Singleflight.LoadTimeout:
			return errors.New("redis.distributed_lock.lease_ttl must exceed redis.singleflight.load_timeout")
		case c.DistributedLock.WaitTimeout <= 0 || c.DistributedLock.WaitTimeout >= c.Singleflight.LoadTimeout:
			return errors.New("redis.distributed_lock.wait_timeout must be positive and shorter than redis.singleflight.load_timeout")
		case c.DistributedLock.PollInterval <= 0 || c.DistributedLock.PollInterval > c.DistributedLock.WaitTimeout:
			return errors.New("redis.distributed_lock.poll_interval must be positive and no longer than redis.distributed_lock.wait_timeout")
		}
	}
	return nil
}
