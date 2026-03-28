package config

import (
	"fmt"
	"os"
	"time"

	"github.com/BurntSushi/toml"
)

// Config is the top-level server configuration.
type Config struct {
	Server ServerConfig `toml:"server"`
	Repos  []RepoConfig `toml:"repos"`
}

// ServerConfig holds HTTP server and sync settings.
type ServerConfig struct {
	Addr         string        `toml:"addr"`
	DataDir      string        `toml:"data_dir"`
	SyncInterval time.Duration `toml:"sync_interval"`
}

// RepoConfig describes an upstream git repository to mirror.
type RepoConfig struct {
	URL   string `toml:"url"`
	Scope string `toml:"scope"`
	Name  string `toml:"name"`
	Token string `toml:"token,omitempty"`
}

// Load reads and parses a TOML config file.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading config: %w", err)
	}

	var cfg Config
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parsing config: %w", err)
	}

	cfg.applyDefaults()

	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}

	return &cfg, nil
}

func (c *Config) applyDefaults() {
	if c.Server.Addr == "" {
		c.Server.Addr = ":8080"
	}
	if c.Server.DataDir == "" {
		c.Server.DataDir = "./data"
	}
	if c.Server.SyncInterval == 0 {
		c.Server.SyncInterval = 5 * time.Minute
	}
}

func (c *Config) validate() error {
	for i, r := range c.Repos {
		if r.URL == "" {
			return fmt.Errorf("repos[%d]: url is required", i)
		}
		if r.Scope == "" {
			return fmt.Errorf("repos[%d]: scope is required", i)
		}
		if r.Name == "" {
			return fmt.Errorf("repos[%d]: name is required", i)
		}
	}
	return nil
}
