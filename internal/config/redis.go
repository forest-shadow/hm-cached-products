package config

import (
	"errors"
	"time"
)

type RedisCacheConfig struct {
	Addr      string        `mapstructure:"addr"`
	Namespace string        `mapstructure:"namespace"`
	TTL       time.Duration `mapstructure:"ttl"`
	StatsTTL  time.Duration `mapstructure:"stats_ttl"`
	Timeout   time.Duration `mapstructure:"timeout"`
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
	if c.Addr != "" && c.Namespace == "" {
		return errors.New("redis.namespace is required when redis.addr is set")
	}
	return nil
}
