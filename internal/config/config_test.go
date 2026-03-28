package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	toml := `
[server]
addr = ":9090"
data_dir = "/tmp/data"
sync_interval = "10m"

[[repos]]
url = "https://github.com/apple/swift-log"
scope = "apple"
name = "swift-log"

[[repos]]
url = "https://github.com/private/lib"
scope = "private"
name = "lib"
token = "ghp_secret"
`
	path := writeTemp(t, toml)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Server.Addr != ":9090" {
		t.Errorf("addr = %q, want :9090", cfg.Server.Addr)
	}
	if cfg.Server.DataDir != "/tmp/data" {
		t.Errorf("data_dir = %q, want /tmp/data", cfg.Server.DataDir)
	}
	if cfg.Server.SyncInterval != 10*time.Minute {
		t.Errorf("sync_interval = %v, want 10m", cfg.Server.SyncInterval)
	}
	if len(cfg.Repos) != 2 {
		t.Fatalf("len(repos) = %d, want 2", len(cfg.Repos))
	}
	if cfg.Repos[1].Token != "ghp_secret" {
		t.Errorf("repos[1].token = %q, want ghp_secret", cfg.Repos[1].Token)
	}
}

func TestLoadDefaults(t *testing.T) {
	toml := `
[[repos]]
url = "https://github.com/apple/swift-log"
scope = "apple"
name = "swift-log"
`
	path := writeTemp(t, toml)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Server.Addr != ":8080" {
		t.Errorf("default addr = %q, want :8080", cfg.Server.Addr)
	}
	if cfg.Server.DataDir != "./data" {
		t.Errorf("default data_dir = %q, want ./data", cfg.Server.DataDir)
	}
	if cfg.Server.SyncInterval != 5*time.Minute {
		t.Errorf("default sync_interval = %v, want 5m", cfg.Server.SyncInterval)
	}
}

func TestLoadValidation(t *testing.T) {
	tests := []struct {
		name string
		toml string
	}{
		{"missing url", `[[repos]]
scope = "a"
name = "b"`},
		{"missing scope", `[[repos]]
url = "https://example.com"
name = "b"`},
		{"missing name", `[[repos]]
url = "https://example.com"
scope = "a"`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := writeTemp(t, tt.toml)
			_, err := Load(path)
			if err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func writeTemp(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}
