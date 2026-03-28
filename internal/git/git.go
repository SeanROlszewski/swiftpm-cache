package git

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

var semverTagRe = regexp.MustCompile(`^v?(\d+\.\d+\.\d+.*)$`)

// Repo represents a bare git repository on disk.
type Repo struct {
	Path string
	URL  string
}

// Clone creates a bare clone of the given URL into dir.
// If the repo already exists, it returns the existing Repo.
func Clone(url, dir, token string) (*Repo, error) {
	if _, err := os.Stat(filepath.Join(dir, "HEAD")); err == nil {
		return &Repo{Path: dir, URL: url}, nil
	}

	authURL := url
	if token != "" {
		authURL = injectToken(url, token)
	}

	cmd := exec.Command("git", "clone", "--bare", "--quiet", authURL, dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("git clone %s: %s: %w", url, string(out), err)
	}

	return &Repo{Path: dir, URL: url}, nil
}

// Fetch fetches all refs from the remote.
func (r *Repo) Fetch(token string) error {
	remoteURL := r.URL
	if token != "" {
		remoteURL = injectToken(r.URL, token)
	}

	cmd := exec.Command("git", "-C", r.Path, "fetch", "--quiet", "--tags", "--prune", remoteURL, "+refs/heads/*:refs/heads/*", "+refs/tags/*:refs/tags/*")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git fetch %s: %s: %w", r.URL, string(out), err)
	}
	return nil
}

// Tags returns all semver tags as a map of version string to git ref.
// Tags like "v1.0.0" are normalized to "1.0.0".
func (r *Repo) Tags() (map[string]string, error) {
	cmd := exec.Command("git", "-C", r.Path, "tag", "-l")
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git tag -l: %w", err)
	}

	tags := make(map[string]string)
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		m := semverTagRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		tags[m[1]] = line
	}
	return tags, nil
}

// ReadFile reads a single file from the given tag's tree.
func (r *Repo) ReadFile(tag, path string) ([]byte, error) {
	cmd := exec.Command("git", "-C", r.Path, "show", tag+":"+path)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git show %s:%s: %w", tag, path, err)
	}
	return out, nil
}

// Archive creates a zip archive of the given tag's tree with the specified prefix.
// The archive excludes .git directories.
func (r *Repo) Archive(tag, prefix string) ([]byte, error) {
	// List all files in the tree
	cmd := exec.Command("git", "-C", r.Path, "ls-tree", "-r", "--name-only", tag)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-tree: %w", err)
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	files := strings.Split(strings.TrimSpace(string(out)), "\n")
	for _, file := range files {
		file = strings.TrimSpace(file)
		if file == "" || strings.HasPrefix(file, ".git/") {
			continue
		}

		content, err := r.ReadFile(tag, file)
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", file, err)
		}

		fw, err := zw.Create(prefix + file)
		if err != nil {
			return nil, fmt.Errorf("creating zip entry %s: %w", file, err)
		}
		if _, err := io.Copy(fw, bytes.NewReader(content)); err != nil {
			return nil, fmt.Errorf("writing zip entry %s: %w", file, err)
		}
	}

	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("closing zip: %w", err)
	}

	return buf.Bytes(), nil
}

// injectToken inserts a token into an HTTPS URL for authentication.
func injectToken(url, token string) string {
	if strings.HasPrefix(url, "https://") {
		return "https://x-access-token:" + token + "@" + strings.TrimPrefix(url, "https://")
	}
	return url
}
