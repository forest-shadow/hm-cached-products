package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadProductUpdateStrategy(t *testing.T) {
	for _, tc := range []struct {
		name    string
		yaml    string
		env     string
		want    ProductUpdateStrategy
		wantErr bool
	}{
		{name: "default", want: ProductUpdateVersioned},
		{name: "optimistic YAML", yaml: "versioned_update", want: ProductUpdateVersioned},
		{name: "pessimistic YAML overrides default", yaml: "select_for_update", want: ProductUpdateSelectForUpdate},
		{name: "environment without YAML key", env: "select_for_update", want: ProductUpdateSelectForUpdate},
		{name: "environment overrides YAML", yaml: "select_for_update", env: "versioned_update", want: ProductUpdateVersioned},
		{name: "invalid YAML", yaml: "typo", wantErr: true},
		{name: "explicit empty YAML", yaml: "''", wantErr: true},
		{name: "invalid environment", env: "typo", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clearConfigEnv(t)
			t.Setenv("APP_ENV", "local")
			if tc.env != "" {
				t.Setenv("APP_POSTGRES_PRODUCT_UPDATE_STRATEGY", tc.env)
			}
			yaml := "app:\n  name: test\n" + testPostgresYAML
			if tc.yaml != "" {
				yaml += "  product_update_strategy: " + tc.yaml + "\n"
			}
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "env.local.yml"), []byte(yaml), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg, err := loadFromDir(dir)
			if tc.wantErr {
				if err == nil || !strings.Contains(err.Error(), "product_update_strategy") {
					t.Fatalf("Load() error = %v, want invalid strategy", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Postgres.ProductUpdateStrategy != tc.want {
				t.Fatalf("strategy = %q, want %q", cfg.Postgres.ProductUpdateStrategy, tc.want)
			}
		})
	}
}
