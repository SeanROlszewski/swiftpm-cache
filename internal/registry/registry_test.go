package registry

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/sean-olszewski/swift-package-server/internal/cache"
	"github.com/sean-olszewski/swift-package-server/internal/config"
)

// createTestRepo creates a temporary git repo for integration tests.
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

	manifest := `// swift-tools-version:5.9
import PackageDescription
let package = Package(name: "TestLib")
`
	if err := os.WriteFile(filepath.Join(dir, "Package.swift"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Sources", ".keep"), nil, 0o644); err != nil {
		os.MkdirAll(filepath.Join(dir, "Sources"), 0o755)
		os.WriteFile(filepath.Join(dir, "Sources", ".keep"), nil, 0o644)
	}

	run("add", ".")
	run("commit", "-m", "initial")

	for _, tag := range tags {
		run("tag", "-a", "--no-sign", "-m", "release "+tag, tag)
	}

	return dir
}

func setupTestServer(t *testing.T) (*httptest.Server, *Handler) {
	t.Helper()

	repoDir := createTestRepo(t, "v1.0.0", "v1.1.0", "v2.0.0")
	dataDir := t.TempDir()

	cfg := &config.Config{
		Server: config.ServerConfig{
			DataDir:      dataDir,
			SyncInterval: time.Hour, // won't fire during tests
		},
		Repos: []config.RepoConfig{
			{
				URL:   repoDir,
				Scope: "test",
				Name:  "TestLib",
			},
		},
	}

	c, err := cache.New(cfg)
	if err != nil {
		t.Fatalf("cache.New: %v", err)
	}

	h := &Handler{Cache: c}
	mux := http.NewServeMux()
	h.Register(mux)

	return httptest.NewServer(mux), h
}

func TestHealthEndpoint(t *testing.T) {
	srv, _ := setupTestServer(t)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/health")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
}

func TestListReleases(t *testing.T) {
	srv, _ := setupTestServer(t)
	defer srv.Close()

	req, _ := http.NewRequest("GET", srv.URL+"/test/TestLib", nil)
	req.Header.Set("Accept", "application/vnd.swift.registry.v1+json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/vnd.swift.registry.v1+json" {
		t.Errorf("content-type = %q", ct)
	}
	if cv := resp.Header.Get("Content-Version"); cv != "1" {
		t.Errorf("content-version = %q, want 1", cv)
	}

	var body map[string]json.RawMessage
	json.NewDecoder(resp.Body).Decode(&body)

	var releases map[string]json.RawMessage
	json.Unmarshal(body["releases"], &releases)

	if len(releases) != 3 {
		t.Errorf("len(releases) = %d, want 3", len(releases))
	}
	for _, v := range []string{"1.0.0", "1.1.0", "2.0.0"} {
		if _, ok := releases[v]; !ok {
			t.Errorf("missing release %s", v)
		}
	}
}

func TestGetRelease(t *testing.T) {
	srv, _ := setupTestServer(t)
	defer srv.Close()

	req, _ := http.NewRequest("GET", srv.URL+"/test/TestLib/1.0.0", nil)
	req.Header.Set("Accept", "application/vnd.swift.registry.v1+json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	var body map[string]any
	json.NewDecoder(resp.Body).Decode(&body)

	if body["id"] != "test.TestLib" {
		t.Errorf("id = %v, want test.TestLib", body["id"])
	}
	if body["version"] != "1.0.0" {
		t.Errorf("version = %v, want 1.0.0", body["version"])
	}

	resources, ok := body["resources"].([]any)
	if !ok || len(resources) == 0 {
		t.Fatal("missing resources")
	}
	res := resources[0].(map[string]any)
	if res["checksum"] == nil || res["checksum"] == "" {
		t.Error("missing checksum")
	}
}

func TestGetManifest(t *testing.T) {
	srv, _ := setupTestServer(t)
	defer srv.Close()

	req, _ := http.NewRequest("GET", srv.URL+"/test/TestLib/1.0.0/Package.swift", nil)
	req.Header.Set("Accept", "application/vnd.swift.registry.v1+swift")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "text/x-swift" {
		t.Errorf("content-type = %q, want text/x-swift", ct)
	}
}

func TestDownloadArchive(t *testing.T) {
	srv, _ := setupTestServer(t)
	defer srv.Close()

	req, _ := http.NewRequest("GET", srv.URL+"/test/TestLib/1.0.0.zip", nil)
	req.Header.Set("Accept", "application/vnd.swift.registry.v1+zip")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/zip" {
		t.Errorf("content-type = %q, want application/zip", ct)
	}
	if digest := resp.Header.Get("Digest"); digest == "" {
		t.Error("missing Digest header")
	}
}

func TestLookupIdentifiers(t *testing.T) {
	srv, _ := setupTestServer(t)
	defer srv.Close()

	// The repo URL is a local path; test the lookup logic
	resp, err := http.Get(srv.URL + "/identifiers?url=nonexistent")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 404 {
		t.Errorf("status = %d, want 404 for unknown URL", resp.StatusCode)
	}
}

func TestLookupIdentifiersMissingParam(t *testing.T) {
	srv, _ := setupTestServer(t)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/identifiers")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 400 {
		t.Errorf("status = %d, want 400", resp.StatusCode)
	}
}

func TestNotFound(t *testing.T) {
	srv, _ := setupTestServer(t)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/nonexistent/pkg")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 404 {
		t.Errorf("status = %d, want 404", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/problem+json" {
		t.Errorf("content-type = %q, want application/problem+json", ct)
	}
}
