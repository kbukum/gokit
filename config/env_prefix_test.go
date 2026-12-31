package config

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/kbukum/gokit/util"
)

type prefixedConfig struct {
	Name string `mapstructure:"name"`
	Path string `mapstructure:"path"`
	HTTP struct {
		MaxBytes int `mapstructure:"max_bytes"`
	} `mapstructure:"http"`
}

func TestLoadConfigBindsOnlyPrefixedEnvVars(t *testing.T) {
	file := filepath.Join(t.TempDir(), "config.yml")
	if err := util.WriteFile(file, []byte("name: from-yaml\npath: ./data\nhttp:\n  max_bytes: 1\n")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NAME", "from-ambient-env")
	t.Setenv("HTTP_MAX_BYTES", "2")

	for name, tc := range map[string]struct {
		opts   []LoaderOption
		prefix string
	}{
		"service name": {prefix: "MY_SERVICE_"},
		"explicit":     {opts: []LoaderOption{WithEnvPrefix("app")}, prefix: "APP_"},
	} {
		t.Run(name, func(t *testing.T) {
			var cfg prefixedConfig
			opts := append([]LoaderOption{WithConfigFile(file), WithoutDiscovery()}, tc.opts...)
			if err := LoadConfig("my-service", &cfg, opts...); err != nil {
				t.Fatal(err)
			}
			if cfg.Name != "from-yaml" || cfg.Path != "./data" || cfg.HTTP.MaxBytes != 1 {
				t.Fatalf("cfg = %+v, want unprefixed variables ignored", cfg)
			}

			t.Setenv(tc.prefix+"NAME", "from-prefixed-env")
			t.Setenv(tc.prefix+"HTTP_MAX_BYTES", "3")
			if err := LoadConfig("my-service", &cfg, opts...); err != nil {
				t.Fatal(err)
			}
			if cfg.Name != "from-prefixed-env" || cfg.HTTP.MaxBytes != 3 {
				t.Fatalf("cfg = %+v, want prefixed overrides", cfg)
			}
		})
	}
}

func TestLoadConfigRequiresAnEnvPrefix(t *testing.T) {
	var cfg prefixedConfig
	for name, load := range map[string]func() error{
		"empty service name": func() error { return LoadConfig("", &cfg, WithoutDiscovery()) },
		"symbols only":       func() error { return LoadConfig("svc", &cfg, WithEnvPrefix("--"), WithoutDiscovery()) },
		"leading digit":      func() error { return LoadConfig("1svc", &cfg, WithoutDiscovery()) },
	} {
		if err := load(); !errors.Is(err, ErrInvalidEnvPrefix) {
			t.Errorf("%s: err = %v, want ErrInvalidEnvPrefix", name, err)
		}
	}
}
