package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadRedisConfig(t *testing.T) {
	const redisYAML = "redis:\n  addr: yaml-redis:6379\n  namespace: yaml_products\n  ttl: 2s\n  stats_ttl: 7s\n  timeout: 250ms\n"
	defaults := RedisCacheConfig{
		Namespace: "products", TTL: 5 * time.Minute,
		StatsTTL: 30 * time.Second, Timeout: 100 * time.Millisecond,
		DistributedLock: DistributedLockConfig{LeaseTTL: 6 * time.Second, WaitTimeout: 500 * time.Millisecond, PollInterval: 25 * time.Millisecond},
		Singleflight:    SingleflightConfig{Enabled: true, LoadTimeout: 5 * time.Second},
	}
	envVars := map[string]string{
		"APP_REDIS_ADDR":      "env-redis:6379",
		"APP_REDIS_NAMESPACE": "env_products",
		"APP_REDIS_TTL":       "41s",
		"APP_REDIS_STATS_TTL": "53s",
		"APP_REDIS_TIMEOUT":   "230ms",
	}
	envConfig := RedisCacheConfig{
		Addr: "env-redis:6379", Namespace: "env_products",
		TTL: 41 * time.Second, StatsTTL: 53 * time.Second, Timeout: 230 * time.Millisecond,
		DistributedLock: DistributedLockConfig{LeaseTTL: 6 * time.Second, WaitTimeout: 500 * time.Millisecond, PollInterval: 25 * time.Millisecond},
		Singleflight:    SingleflightConfig{Enabled: true, LoadTimeout: 5 * time.Second},
	}
	partialYAML := defaults
	partialYAML.Addr = "yaml-redis:6379"
	partialEnv := defaults
	partialEnv.TTL = 9 * time.Second
	type testCase struct {
		name    string
		yaml    string
		vars    map[string]string
		want    RedisCacheConfig
		wantErr string
	}
	tests := []testCase{
		{name: "defaults disable cache", want: defaults},
		{
			name: "YAML values", yaml: redisYAML,
			want: RedisCacheConfig{Addr: "yaml-redis:6379", Namespace: "yaml_products",
				TTL: 2 * time.Second, StatsTTL: 7 * time.Second, Timeout: 250 * time.Millisecond,
				DistributedLock: DistributedLockConfig{LeaseTTL: 6 * time.Second, WaitTimeout: 500 * time.Millisecond, PollInterval: 25 * time.Millisecond},
				Singleflight:    SingleflightConfig{Enabled: true, LoadTimeout: 5 * time.Second}},
		},
		{name: "all environment values override YAML", yaml: redisYAML, vars: envVars, want: envConfig},
		{name: "all environment values without Redis YAML keys", vars: envVars, want: envConfig},
		{name: "partial YAML keeps defaults", yaml: "redis:\n  addr: yaml-redis:6379\n", want: partialYAML},
		{name: "partial environment keeps defaults", vars: map[string]string{"APP_REDIS_TTL": "9s"}, want: partialEnv},
		{name: "empty namespace with cache enabled", yaml: "redis:\n  addr: yaml-redis:6379\n  namespace: ''\n", wantErr: "redis.namespace"},
		{name: "invalid YAML duration", yaml: "redis:\n  timeout: tomorrow\n", wantErr: "timeout"},
		{name: "invalid environment duration", vars: map[string]string{"APP_REDIS_TTL": "tomorrow"}, wantErr: "ttl"},
	}
	for _, key := range []string{"ttl", "stats_ttl", "timeout"} {
		for _, value := range []string{"0s", "-1s"} {
			tests = append(tests, testCase{
				name: key + "=" + value,
				vars: map[string]string{"APP_REDIS_" + strings.ToUpper(key): value}, wantErr: "redis." + key,
			})
		}
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			clearConfigEnv(t)
			t.Setenv("APP_ENV", "local")
			for key, value := range tc.vars {
				t.Setenv(key, value)
			}
			dir := t.TempDir()
			data := "app:\n  name: test\n" + testPostgresYAML + tc.yaml
			if err := os.WriteFile(filepath.Join(dir, "env.local.yml"), []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg, err := loadFromDir(dir)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("Load() error = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Redis != tc.want {
				t.Fatalf("Redis config = %+v, want %+v", cfg.Redis, tc.want)
			}
		})
	}
}

func TestSingleflightConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name    string
		yaml    string
		env     map[string]string
		want    SingleflightConfig
		wantErr string
	}{
		{name: "YAML sets shared timeout", yaml: "redis:\n  singleflight:\n    load_timeout: 2s\n", want: SingleflightConfig{Enabled: true, LoadTimeout: 2 * time.Second}},
		{name: "YAML disables singleflight", yaml: "redis:\n  singleflight:\n    enabled: false\n", want: SingleflightConfig{LoadTimeout: 5 * time.Second}},
		{name: "environment overrides YAML", yaml: "redis:\n  singleflight:\n    enabled: false\n", env: map[string]string{"APP_REDIS_SINGLEFLIGHT_ENABLED": "true", "APP_REDIS_SINGLEFLIGHT_LOAD_TIMEOUT": "2s"}, want: SingleflightConfig{Enabled: true, LoadTimeout: 2 * time.Second}},
		{name: "environment disables singleflight", env: map[string]string{"APP_REDIS_SINGLEFLIGHT_ENABLED": "false"}, want: SingleflightConfig{LoadTimeout: 5 * time.Second}},
		{name: "zero shared timeout", env: map[string]string{"APP_REDIS_SINGLEFLIGHT_LOAD_TIMEOUT": "0s"}, wantErr: "singleflight.load_timeout"},
		{name: "negative shared timeout", env: map[string]string{"APP_REDIS_SINGLEFLIGHT_LOAD_TIMEOUT": "-1s"}, wantErr: "singleflight.load_timeout"},
		{name: "invalid bool", env: map[string]string{"APP_REDIS_SINGLEFLIGHT_ENABLED": "yesplease"}, wantErr: "singleflight"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clearConfigEnv(t)
			t.Setenv("APP_ENV", "local")
			for key, value := range tc.env {
				t.Setenv(key, value)
			}
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "env.local.yml"), []byte("app:\n  name: test\n"+testPostgresYAML+tc.yaml), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg, err := loadFromDir(dir)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %v, want %s", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Redis.Singleflight != tc.want {
				t.Fatalf("singleflight = %+v, want %+v", cfg.Redis.Singleflight, tc.want)
			}
		})
	}
}

func TestDistributedLockConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name    string
		yaml    string
		env     map[string]string
		wantErr string
	}{
		{name: "YAML enables lease", yaml: "redis:\n  addr: redis:6379\n  singleflight:\n    enabled: true\n    load_timeout: 2s\n  distributed_lock:\n    enabled: true\n    lease_ttl: 3s\n    wait_timeout: 100ms\n    poll_interval: 10ms\n"},
		{name: "environment overrides YAML", yaml: "redis:\n  singleflight:\n    enabled: false\n", env: map[string]string{"APP_REDIS_ADDR": "redis:6379", "APP_REDIS_SINGLEFLIGHT_ENABLED": "true", "APP_REDIS_SINGLEFLIGHT_LOAD_TIMEOUT": "2s", "APP_REDIS_DISTRIBUTED_LOCK_ENABLED": "true", "APP_REDIS_DISTRIBUTED_LOCK_LEASE_TTL": "3s", "APP_REDIS_DISTRIBUTED_LOCK_WAIT_TIMEOUT": "100ms", "APP_REDIS_DISTRIBUTED_LOCK_POLL_INTERVAL": "10ms"}},
		{name: "lease needs Redis", env: map[string]string{"APP_REDIS_DISTRIBUTED_LOCK_ENABLED": "true"}, wantErr: "requires redis.addr"},
		{name: "lease needs local singleflight", env: map[string]string{"APP_REDIS_ADDR": "redis:6379", "APP_REDIS_DISTRIBUTED_LOCK_ENABLED": "true", "APP_REDIS_SINGLEFLIGHT_ENABLED": "false"}, wantErr: "requires redis.singleflight.enabled"},
		{name: "lease must outlive shared load", env: map[string]string{"APP_REDIS_ADDR": "redis:6379", "APP_REDIS_DISTRIBUTED_LOCK_ENABLED": "true", "APP_REDIS_DISTRIBUTED_LOCK_LEASE_TTL": "5s"}, wantErr: "lease_ttl"},
		{name: "wait leaves time for SQL", env: map[string]string{"APP_REDIS_ADDR": "redis:6379", "APP_REDIS_DISTRIBUTED_LOCK_ENABLED": "true", "APP_REDIS_DISTRIBUTED_LOCK_WAIT_TIMEOUT": "5s"}, wantErr: "wait_timeout"},
		{name: "positive wait", env: map[string]string{"APP_REDIS_ADDR": "redis:6379", "APP_REDIS_DISTRIBUTED_LOCK_ENABLED": "true", "APP_REDIS_DISTRIBUTED_LOCK_WAIT_TIMEOUT": "0s"}, wantErr: "wait_timeout"},
		{name: "positive polling", env: map[string]string{"APP_REDIS_ADDR": "redis:6379", "APP_REDIS_DISTRIBUTED_LOCK_ENABLED": "true", "APP_REDIS_DISTRIBUTED_LOCK_POLL_INTERVAL": "0s"}, wantErr: "poll_interval"},
		{name: "poll fits wait", env: map[string]string{"APP_REDIS_ADDR": "redis:6379", "APP_REDIS_DISTRIBUTED_LOCK_ENABLED": "true", "APP_REDIS_DISTRIBUTED_LOCK_POLL_INTERVAL": "1s"}, wantErr: "poll_interval"},
		{name: "positive shared timeout", env: map[string]string{"APP_REDIS_SINGLEFLIGHT_LOAD_TIMEOUT": "0s"}, wantErr: "singleflight.load_timeout"},
		{name: "invalid bool", env: map[string]string{"APP_REDIS_SINGLEFLIGHT_ENABLED": "yesplease"}, wantErr: "singleflight"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clearConfigEnv(t)
			t.Setenv("APP_ENV", "local")
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "env.local.yml"), []byte("app:\n  name: test\n"+testPostgresYAML+tc.yaml), 0600); err != nil {
				t.Fatal(err)
			}
			cfg, err := loadFromDir(dir)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %v, want %s", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Redis.Singleflight != (SingleflightConfig{Enabled: true, LoadTimeout: 2 * time.Second}) || cfg.Redis.DistributedLock != (DistributedLockConfig{Enabled: true, LeaseTTL: 3 * time.Second, WaitTimeout: 100 * time.Millisecond, PollInterval: 10 * time.Millisecond}) {
				t.Fatalf("unexpected stampede config: %+v", cfg.Redis)
			}
		})
	}
}
