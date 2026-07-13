package main

import (
	"log"
	"net/http"
	"os"

	"github.com/akive/xallet/backend/internal/runtime"
)

func main() {
	port := envOr("PORT", "8090")
	root := envOr("XALLET_ROOT", ".")
	host := runtime.HostKind(envOr("XALLET_HOST_KIND", string(runtime.HostDesktop)))
	statePath := envOr("XALLET_STATE_PATH", runtime.DefaultStatePath(root))

	catalog, err := runtime.NewCatalogFromRegistry(root)
	if err != nil {
		log.Fatalf("load registry catalog: %v", err)
	}
	store, err := runtime.NewPersistentStore(host, catalog, statePath)
	if err != nil {
		log.Fatalf("load runtime state: %v", err)
	}
	supervisor := runtime.NewSupervisor(root, host, store, nil)
	server := runtime.NewServer(host, catalog, store, supervisor)

	log.Printf("xalletd listening on :%s for host=%s root=%s state=%s\n", port, host, root, statePath)
	if err := http.ListenAndServe(":"+port, server.Routes()); err != nil {
		log.Fatalf("xalletd server error: %v", err)
	}
}

func envOr(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}
