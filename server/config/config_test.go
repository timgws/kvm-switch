package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadWithoutTLS(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[layout]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.TLS != nil && cfg.TLS.Enabled {
		t.Fatal("unexpected TLS")
	}
}
