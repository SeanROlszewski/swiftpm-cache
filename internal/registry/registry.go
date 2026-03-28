package registry

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"

	"github.com/sean-olszewski/swift-package-server/internal/cache"
)

const contentVersion = "1"

// Handler provides HTTP handlers for the SE-0292 Swift Package Registry API.
type Handler struct {
	Cache *cache.Cache
}

// Register mounts all registry routes on the given mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /health", h.Health)
	mux.HandleFunc("GET /identifiers", h.LookupIdentifiers)
	mux.HandleFunc("GET /{scope}/{name}", h.ListReleases)
	mux.HandleFunc("GET /{scope}/{name}/{version}", h.GetRelease)
	mux.HandleFunc("GET /{scope}/{name}/{version}/Package.swift", h.GetManifest)
}

// LoggingMiddleware wraps a handler to log all requests.
func LoggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.Printf(">> %s %s (Accept: %s)", r.Method, r.URL.String(), r.Header.Get("Accept"))
		next.ServeHTTP(w, r)
	})
}

// Health is a simple health check endpoint.
func (h *Handler) Health(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

// ListReleases implements GET /{scope}/{name}.
func (h *Handler) ListReleases(w http.ResponseWriter, r *http.Request) {
	scope := r.PathValue("scope")
	name := r.PathValue("name")

	// Handle .zip downloads: /{scope}/{name}/{version}.zip
	// net/http routes "1.0.0.zip" to {name} if no better match
	if strings.HasSuffix(name, ".zip") {
		// This shouldn't happen with our routing, but handle gracefully
		problemResponse(w, http.StatusNotFound, "not found")
		return
	}

	releases, err := h.Cache.ListReleases(scope, name)
	if err != nil {
		problemResponse(w, http.StatusNotFound, err.Error())
		return
	}

	type releaseEntry struct {
		URL string `json:"url"`
	}

	result := make(map[string]releaseEntry)
	versions := make([]string, 0, len(releases))
	for v := range releases {
		versions = append(versions, v)
		result[v] = releaseEntry{
			URL: fmt.Sprintf("%s/%s/%s/%s", baseURL(r), scope, name, v),
		}
	}

	sort.Strings(versions)

	resp := map[string]any{
		"releases": result,
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Version", contentVersion)
	if len(versions) > 0 {
		latest := versions[len(versions)-1]
		w.Header().Set("Link", fmt.Sprintf(`<%s/%s/%s/%s>; rel="latest-version"`, baseURL(r), scope, name, latest))
	}
	json.NewEncoder(w).Encode(resp)
}

// GetRelease implements GET /{scope}/{name}/{version}.
// Also handles GET /{scope}/{name}/{version}.zip via suffix detection.
func (h *Handler) GetRelease(w http.ResponseWriter, r *http.Request) {
	scope := r.PathValue("scope")
	name := r.PathValue("name")
	version := r.PathValue("version")

	// Handle .zip suffix: /{scope}/{name}/{version}.zip
	if strings.HasSuffix(version, ".zip") {
		version = strings.TrimSuffix(version, ".zip")
		h.serveArchive(w, r, scope, name, version)
		return
	}

	releases, err := h.Cache.ListReleases(scope, name)
	if err != nil {
		problemResponse(w, http.StatusNotFound, err.Error())
		return
	}

	if _, ok := releases[version]; !ok {
		problemResponse(w, http.StatusNotFound, fmt.Sprintf("version %s not found", version))
		return
	}

	// Build the source archive to get the checksum
	_, checksum, err := h.Cache.GetSourceArchive(scope, name, version)
	if err != nil {
		problemResponse(w, http.StatusInternalServerError, err.Error())
		return
	}

	resp := map[string]any{
		"id":      scope + "." + name,
		"version": version,
		"resources": []map[string]any{
			{
				"name":     "source-archive",
				"type":     "application/zip",
				"checksum": checksum,
			},
		},
		"metadata": map[string]any{
			"repositoryURLs": []string{h.repoURL(scope, name)},
		},
	}

	// Build Link headers for version navigation
	versions := sortedVersions(releases)
	links := versionLinks(baseURL(r), scope, name, version, versions)

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Version", contentVersion)
	if links != "" {
		w.Header().Set("Link", links)
	}
	json.NewEncoder(w).Encode(resp)
}

// GetManifest implements GET /{scope}/{name}/{version}/Package.swift.
func (h *Handler) GetManifest(w http.ResponseWriter, r *http.Request) {
	scope := r.PathValue("scope")
	name := r.PathValue("name")
	version := r.PathValue("version")
	swiftVersion := r.URL.Query().Get("swift-version")

	data, err := h.Cache.GetManifest(scope, name, version, swiftVersion)
	if err != nil {
		problemResponse(w, http.StatusNotFound, err.Error())
		return
	}

	w.Header().Set("Content-Type", "text/x-swift")
	w.Header().Set("Content-Version", contentVersion)
	w.Write(data)
}

// serveArchive handles GET /{scope}/{name}/{version}.zip.
func (h *Handler) serveArchive(w http.ResponseWriter, r *http.Request, scope, name, version string) {
	data, checksum, err := h.Cache.GetSourceArchive(scope, name, version)
	if err != nil {
		problemResponse(w, http.StatusNotFound, err.Error())
		return
	}

	digestB64 := base64.StdEncoding.EncodeToString(hexToBytes(checksum))

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Version", contentVersion)
	w.Header().Set("Digest", "sha-256="+digestB64)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-%s.zip"`, name, version))
	w.Write(data)
}

// LookupIdentifiers implements GET /identifiers?url={repositoryURL}.
func (h *Handler) LookupIdentifiers(w http.ResponseWriter, r *http.Request) {
	repoURL := r.URL.Query().Get("url")
	if repoURL == "" {
		problemResponse(w, http.StatusBadRequest, "url query parameter is required")
		return
	}

	ids := h.Cache.LookupByURL(repoURL)
	if len(ids) == 0 {
		problemResponse(w, http.StatusNotFound, "no packages found for URL")
		return
	}

	resp := map[string]any{
		"identifiers": ids,
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Version", contentVersion)
	json.NewEncoder(w).Encode(resp)
}

func (h *Handler) repoURL(scope, name string) string {
	if p, ok := h.Cache.GetPackage(scope, name); ok {
		return p.URL
	}
	return ""
}

func problemResponse(w http.ResponseWriter, status int, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.Header().Set("Content-Version", contentVersion)
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{
		"status": status,
		"detail": detail,
	})
}

func baseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if fwd := r.Header.Get("X-Forwarded-Proto"); fwd != "" {
		scheme = fwd
	}
	return scheme + "://" + r.Host
}

func sortedVersions(releases map[string]string) []string {
	versions := make([]string, 0, len(releases))
	for v := range releases {
		versions = append(versions, v)
	}
	sort.Strings(versions)
	return versions
}

func versionLinks(base, scope, name, current string, versions []string) string {
	var links []string
	for i, v := range versions {
		if v == current {
			if i > 0 {
				links = append(links, fmt.Sprintf(`<%s/%s/%s/%s>; rel="predecessor-version"`, base, scope, name, versions[i-1]))
			}
			if i < len(versions)-1 {
				links = append(links, fmt.Sprintf(`<%s/%s/%s/%s>; rel="successor-version"`, base, scope, name, versions[i+1]))
			}
			break
		}
	}
	if len(versions) > 0 {
		links = append(links, fmt.Sprintf(`<%s/%s/%s/%s>; rel="latest-version"`, base, scope, name, versions[len(versions)-1]))
	}
	return strings.Join(links, ", ")
}

func hexToBytes(h string) []byte {
	b := make([]byte, len(h)/2)
	for i := 0; i < len(h); i += 2 {
		fmt.Sscanf(h[i:i+2], "%02x", &b[i/2])
	}
	return b
}
