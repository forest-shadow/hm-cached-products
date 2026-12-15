package config

import (
	"time"

	"github.com/spf13/viper"
)

func setDefaults(v *viper.Viper, appEnv AppEnv) {
	for key, value := range map[string]any{
		"app.name":                             "",
		"app.env":                              string(appEnv),
		"http_server.addr":                     ":8080",
		"http_server.read_timeout":             time.Duration(0),
		"http_server.read_header_timeout":      5 * time.Second,
		"http_server.write_timeout":            time.Duration(0),
		"http_server.idle_timeout":             60 * time.Second,
		"http_server.shutdown_timeout":         10 * time.Second,
		"logger.level":                         string(LogLevelDebug),
		"logger.format":                        string(DefaultLogFormat(appEnv)),
		"postgres.product_update_strategy":     string(ProductUpdateVersioned),
		"redis.addr":                           "",
		"redis.namespace":                      "products",
		"redis.ttl":                            5 * time.Minute,
		"redis.stats_ttl":                      30 * time.Second,
		"redis.timeout":                        100 * time.Millisecond,
		"redis.singleflight.enabled":           true,
		"redis.singleflight.load_timeout":      5 * time.Second,
		"redis.distributed_lock.enabled":       false,
		"redis.distributed_lock.lease_ttl":     6 * time.Second,
		"redis.distributed_lock.wait_timeout":  500 * time.Millisecond,
		"redis.distributed_lock.poll_interval": 25 * time.Millisecond,
	} {
		v.SetDefault(key, value)
	}
}
