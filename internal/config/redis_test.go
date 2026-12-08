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
				TTL: 2 * time.Second, StatsTTL: 7 * time.Second, Timeout: 250 * time.Millisecond},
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
