# swift-package-server

A lightweight caching proxy that serves Swift packages to your team using the [Swift Package Registry](https://github.com/swiftlang/swift-evolution/blob/main/proposals/0292-package-registry-service.md) protocol (SE-0292).

Point it at a list of git repositories, and it turns your machine into a local Swift package registry. Your team's Xcode and SwiftPM builds resolve dependencies from the cache instead of hitting GitHub (or other remotes) every time.

## Why use this?

- **Faster builds.** Packages are cloned once to the server and served locally. No repeated network round-trips to GitHub for every developer or CI runner.
- **Offline resilience.** Once packages are cached, builds work even if the upstream host is down or unreachable.
- **Works with private repos.** Configure tokens once on the server. Developers don't need individual credentials for every upstream dependency.
- **Zero client plugins.** SwiftPM natively supports package registries. Clients just add a one-line registry configuration -- no tools to install.

## How it works

1. On startup, the server clones each configured repository as a bare git mirror.
2. It periodically fetches new tags from upstream (default: every 5 minutes).
3. When SwiftPM asks for a package, the server translates git tags into registry releases and serves source archives as zip files.
4. Archives are cached on disk after the first build, so subsequent requests are instant.

## Dependencies

| Dependency | Version | Notes |
|---|---|---|
| **Go** | 1.22+ | Required to build from source. [Install Go](https://go.dev/dl/) |
| **Git** | 2.x | Required at runtime for cloning and fetching upstream repos |
| **Docker** (optional) | Any | For containerized deployment. Git is included in the image |

The server has one Go dependency ([BurntSushi/toml](https://github.com/BurntSushi/toml)) and no CGO requirement.

## Quickstart

### Build from source

```bash
git clone https://github.com/sean-olszewski/swift-package-server.git
cd swift-package-server
go build -o swift-package-server ./cmd/swift-package-server
```

### Configure

Copy the example config and edit it with your repositories:

```bash
cp config.example.toml config.toml
```

```toml
[server]
addr = ":8080"
data_dir = "./data"
sync_interval = "5m"

[[repos]]
url = "https://github.com/apple/swift-log"
scope = "apple"
name = "swift-log"

[[repos]]
url = "https://github.com/apple/swift-argument-parser"
scope = "apple"
name = "swift-argument-parser"

# Private repos with authentication:
# [[repos]]
# url = "https://github.com/my-org/internal-lib"
# scope = "my-org"
# name = "internal-lib"
# token = "ghp_xxxxxxxxxxxxxxxxxxxx"
```

Each repo entry requires:

| Field | Description |
|---|---|
| `url` | Git clone URL of the upstream repository |
| `scope` | Registry scope (typically the org or owner name) |
| `name` | Package name (typically the repo name) |
| `token` | *(optional)* Access token for private HTTPS repos |

Server settings:

| Field | Default | Description |
|---|---|---|
| `addr` | `:8080` | Listen address |
| `data_dir` | `./data` | Where git clones and zip archives are stored |
| `sync_interval` | `5m` | How often to fetch new tags from upstream |

### Run

```bash
./swift-package-server -config config.toml
```

The server will clone all configured repos on startup, then begin serving on the configured address.

### Run with Docker

```bash
docker build -t swift-package-server .

docker run -d \
  -p 8080:8080 \
  -v ./config.toml:/etc/swift-package-server/config.toml:ro \
  -v swift-pkg-data:/data \
  swift-package-server
```

## Client setup

Configure SwiftPM to resolve packages from your server instead of (or in addition to) upstream sources.

### Per-project

In your Swift project directory:

```bash
# Set the registry for a specific scope
swift package-registry set --scope apple https://your-server:8080

# Or set it as the default registry for all scopes
swift package-registry set https://your-server:8080
```

Then declare dependencies using registry identifiers in your `Package.swift`:

```swift
dependencies: [
    .package(id: "apple.swift-log", from: "1.5.0"),
]
```

### Manual configuration

If SwiftPM's CLI rejects your URL (e.g., plain HTTP), create the config file directly:

```bash
mkdir -p .swiftpm/configuration
```

```json
// .swiftpm/configuration/registries.json
{
  "registries": {
    "apple": {
      "url": "http://your-server:8080",
      "supportsAvailability": false
    }
  },
  "security": {
    "default": {
      "signing": {
        "onUnsigned": "silentAllow"
      }
    }
  },
  "version": 1
}
```

The `"onUnsigned": "silentAllow"` setting is required because this server does not sign packages. For production use behind TLS, you can use the `swift package-registry set` CLI instead.

### Global (all projects)

```bash
swift package-registry set --global --scope apple https://your-server:8080
```

## API endpoints

The server implements these SE-0292 registry endpoints:

| Method | Path | Description |
|---|---|---|
| `GET` | `/{scope}/{name}` | List all releases for a package |
| `GET` | `/{scope}/{name}/{version}` | Get release metadata (checksum, repo URL) |
| `GET` | `/{scope}/{name}/{version}/Package.swift` | Get the package manifest |
| `GET` | `/{scope}/{name}/{version}.zip` | Download the source archive |
| `GET` | `/identifiers?url={repoURL}` | Look up package ID by repository URL |
| `GET` | `/health` | Health check |

## Running tests

```bash
go test ./...
```

Tests create temporary git repositories on disk, so `git` must be available. No network access or Docker is required.

## License

MIT
