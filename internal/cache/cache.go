package cache

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/sean-olszewski/swift-package-server/internal/config"
	"github.com/sean-olszewski/swift-package-server/internal/git"
)

// Package represents a cached package with its scope, name, and git repo.
type Package struct {
	Scope string
	Name  string
	Repo  *git.Repo
	Token string
	URL   string
}

// Cache manages the set of mirrored packages and their zip archives.
type Cache struct {
	mu       sync.RWMutex
	packages map[string]*Package // keyed by "scope/name"
	dataDir  string
}

// New creates a Cache and pre-fetches all configured repos.
func New(cfg *config.Config) (*Cache, error) {
	c := &Cache{
		packages: make(map[string]*Package),
		dataDir:  cfg.Server.DataDir,
	}

	gitDir := filepath.Join(c.dataDir, "git")
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		return nil, fmt.Errorf("creating git dir: %w", err)
	}

	archiveDir := filepath.Join(c.dataDir, "archives")
	if err := os.MkdirAll(archiveDir, 0o755); err != nil {
		return nil, fmt.Errorf("creating archive dir: %w", err)
	}

	for _, rc := range cfg.Repos {
		repoDir := filepath.Join(gitDir, repoDirName(rc.URL))
		repo, err := git.Clone(rc.URL, repoDir, rc.Token)
		if err != nil {
			return nil, fmt.Errorf("cloning %s: %w", rc.URL, err)
		}

		key := rc.Scope + "/" + rc.Name
		c.packages[key] = &Package{
			Scope: rc.Scope,
			Name:  rc.Name,
			Repo:  repo,
			Token: rc.Token,
			URL:   rc.URL,
		}
		log.Printf("cached package %s from %s", key, rc.URL)
	}

	return c, nil
}

// StartSync runs periodic git fetch for all repos.
func (c *Cache) StartSync(interval time.Duration) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for range ticker.C {
			c.syncAll()
		}
	}()
}

func (c *Cache) syncAll() {
	c.mu.RLock()
	pkgs := make([]*Package, 0, len(c.packages))
	for _, p := range c.packages {
		pkgs = append(pkgs, p)
	}
	c.mu.RUnlock()

	for _, p := range pkgs {
		if err := p.Repo.Fetch(p.Token); err != nil {
			log.Printf("sync error for %s/%s: %v", p.Scope, p.Name, err)
		} else {
			log.Printf("synced %s/%s", p.Scope, p.Name)
		}
	}
}

// GetPackage returns a cached package by scope and name.
func (c *Cache) GetPackage(scope, name string) (*Package, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	p, ok := c.packages[scope+"/"+name]
	return p, ok
}

// ListReleases returns all semver versions for a package.
func (c *Cache) ListReleases(scope, name string) (map[string]string, error) {
	p, ok := c.GetPackage(scope, name)
	if !ok {
		return nil, fmt.Errorf("package %s/%s not found", scope, name)
	}
	return p.Repo.Tags()
}

// GetManifest returns the Package.swift content for a specific version.
// swiftVersion is optional; if set, looks for Package@swift-{version}.swift first.
func (c *Cache) GetManifest(scope, name, version, swiftVersion string) ([]byte, error) {
	p, ok := c.GetPackage(scope, name)
	if !ok {
		return nil, fmt.Errorf("package %s/%s not found", scope, name)
	}

	tags, err := p.Repo.Tags()
	if err != nil {
		return nil, err
	}
	tag, ok := tags[version]
	if !ok {
		return nil, fmt.Errorf("version %s not found", version)
	}

	if swiftVersion != "" {
		manifest := fmt.Sprintf("Package@swift-%s.swift", swiftVersion)
		data, err := p.Repo.ReadFile(tag, manifest)
		if err == nil {
			return data, nil
		}
	}

	return p.Repo.ReadFile(tag, "Package.swift")
}

// GetSourceArchive returns the zip archive for a specific version.
// It caches the archive on disk after first build.
func (c *Cache) GetSourceArchive(scope, name, version string) ([]byte, string, error) {
	p, ok := c.GetPackage(scope, name)
	if !ok {
		return nil, "", fmt.Errorf("package %s/%s not found", scope, name)
	}

	archivePath := filepath.Join(c.dataDir, "archives", scope, name, version+".zip")

	// Return cached archive if it exists
	if data, err := os.ReadFile(archivePath); err == nil {
		checksum := sha256Hex(data)
		return data, checksum, nil
	}

	tags, err := p.Repo.Tags()
	if err != nil {
		return nil, "", err
	}
	tag, ok := tags[version]
	if !ok {
		return nil, "", fmt.Errorf("version %s not found", version)
	}

	prefix := name + "-" + version + "/"
	data, err := p.Repo.Archive(tag, prefix)
	if err != nil {
		return nil, "", fmt.Errorf("building archive: %w", err)
	}

	// Cache to disk
	if err := os.MkdirAll(filepath.Dir(archivePath), 0o755); err != nil {
		log.Printf("warning: could not create archive dir: %v", err)
	} else if err := os.WriteFile(archivePath, data, 0o644); err != nil {
		log.Printf("warning: could not cache archive: %v", err)
	}

	checksum := sha256Hex(data)
	return data, checksum, nil
}

// LookupByURL returns the package identifier (scope.name) for a repository URL.
func (c *Cache) LookupByURL(repoURL string) []string {
	c.mu.RLock()
	defer c.mu.RUnlock()

	normalized := normalizeURL(repoURL)
	var ids []string
	for _, p := range c.packages {
		if normalizeURL(p.URL) == normalized {
			ids = append(ids, p.Scope+"."+p.Name)
		}
	}
	return ids
}

func sha256Hex(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func normalizeURL(rawURL string) string {
	rawURL = strings.TrimSuffix(rawURL, ".git")
	rawURL = strings.ToLower(rawURL)
	if u, err := url.Parse(rawURL); err == nil {
		return u.Host + u.Path
	}
	return rawURL
}

func repoDirName(repoURL string) string {
	u, err := url.Parse(repoURL)
	if err != nil {
		return strings.ReplaceAll(repoURL, "/", "_")
	}
	return filepath.Join(u.Host, strings.TrimPrefix(u.Path, "/")) + ".git"
}
