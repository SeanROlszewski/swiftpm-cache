package main

import (
	"flag"
	"log"
	"net/http"

	"github.com/sean-olszewski/swift-package-server/internal/cache"
	"github.com/sean-olszewski/swift-package-server/internal/config"
	"github.com/sean-olszewski/swift-package-server/internal/registry"
)

func main() {
	configPath := flag.String("config", "config.toml", "path to TOML config file")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("loading config: %v", err)
	}

	c, err := cache.New(cfg)
	if err != nil {
		log.Fatalf("initializing cache: %v", err)
	}

	c.StartSync(cfg.Server.SyncInterval)
	log.Printf("sync interval: %s", cfg.Server.SyncInterval)

	h := &registry.Handler{Cache: c}
	mux := http.NewServeMux()
	h.Register(mux)

	log.Printf("listening on %s", cfg.Server.Addr)
	if err := http.ListenAndServe(cfg.Server.Addr, registry.LoggingMiddleware(mux)); err != nil {
		log.Fatalf("server error: %v", err)
	}
}
