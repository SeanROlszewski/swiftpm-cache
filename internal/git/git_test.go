package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// createTestRepo creates a temporary git repo with a Package.swift and tagged versions.
func createTestRepo(t *testing.T, tags ...string) string {
	t.Helper()
	dir := t.TempDir()

	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=test",
			"GIT_AUTHOR_EMAIL=test@test.com",
			"GIT_COMMITTER_NAME=test",
			"GIT_COMMITTER_EMAIL=test@test.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s: %v", args, out, err)
		}
	}

	run("init")
	run("checkout", "-b", "main")

	// Write a Package.swift
	manifest := `// swift-tools-version:5.9
import PackageDescription
let package = Package(name: "TestLib")
`
	if err := os.WriteFile(filepath.Join(dir, "Package.swift"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	run("add", ".")
	run("commit", "-m", "initial")

	for _, tag := range tags {
		run("tag", "-a", "--no-sign", "-m", "release "+tag, tag)
	}

	return dir
}

func TestCloneAndTags(t *testing.T) {
	src := createTestRepo(t, "1.0.0", "v1.1.0", "v2.0.0", "not-semver")

	bareDir := filepath.Join(t.TempDir(), "test.git")
	repo, err := Clone(src, bareDir, "")
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}

	tags, err := repo.Tags()
	if err != nil {
		t.Fatalf("Tags: %v", err)
	}

	// Should have 3 semver tags, "not-semver" should be excluded
	if len(tags) != 3 {
		t.Errorf("len(tags) = %d, want 3; tags = %v", len(tags), tags)
	}

	// Check normalization: "v1.1.0" tag -> "1.1.0" key
	if _, ok := tags["1.1.0"]; !ok {
		t.Errorf("missing normalized version 1.1.0; tags = %v", tags)
	}
	if _, ok := tags["1.0.0"]; !ok {
		t.Errorf("missing version 1.0.0; tags = %v", tags)
	}
	if _, ok := tags["2.0.0"]; !ok {
		t.Errorf("missing normalized version 2.0.0; tags = %v", tags)
	}
}

func TestCloneExisting(t *testing.T) {
	src := createTestRepo(t, "1.0.0")
	bareDir := filepath.Join(t.TempDir(), "test.git")

	// Clone once
	_, err := Clone(src, bareDir, "")
	if err != nil {
		t.Fatalf("first Clone: %v", err)
	}

	// Clone again — should return existing
	repo, err := Clone(src, bareDir, "")
	if err != nil {
		t.Fatalf("second Clone: %v", err)
	}
	if repo.Path != bareDir {
		t.Errorf("path = %q, want %q", repo.Path, bareDir)
	}
}

func TestReadFile(t *testing.T) {
	src := createTestRepo(t, "1.0.0")
	bareDir := filepath.Join(t.TempDir(), "test.git")

	repo, err := Clone(src, bareDir, "")
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}

	data, err := repo.ReadFile("1.0.0", "Package.swift")
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}

	if len(data) == 0 {
		t.Error("Package.swift is empty")
	}
}

func TestArchive(t *testing.T) {
	src := createTestRepo(t, "1.0.0")
	bareDir := filepath.Join(t.TempDir(), "test.git")

	repo, err := Clone(src, bareDir, "")
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}

	data, err := repo.Archive("1.0.0", "TestLib-1.0.0/")
	if err != nil {
		t.Fatalf("Archive: %v", err)
	}

	if len(data) == 0 {
		t.Error("archive is empty")
	}

	// Verify it's a valid zip by checking the magic bytes
	if data[0] != 'P' || data[1] != 'K' {
		t.Error("archive does not start with PK zip magic bytes")
	}
}

func TestFetch(t *testing.T) {
	src := createTestRepo(t, "1.0.0")
	bareDir := filepath.Join(t.TempDir(), "test.git")

	repo, err := Clone(src, bareDir, "")
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}

	// Add a new tag to the source
	cmd := exec.Command("git", "-C", src, "tag", "-a", "--no-sign", "-m", "release 2.0.0", "2.0.0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git tag: %s: %v", out, err)
	}

	// Fetch should pick up the new tag
	if err := repo.Fetch(""); err != nil {
		t.Fatalf("Fetch: %v", err)
	}

	tags, err := repo.Tags()
	if err != nil {
		t.Fatalf("Tags: %v", err)
	}

	if _, ok := tags["2.0.0"]; !ok {
		t.Errorf("missing fetched version 2.0.0; tags = %v", tags)
	}
}
