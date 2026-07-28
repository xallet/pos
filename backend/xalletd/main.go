package main

import (
	"log"
	"net"
	"net/http"
	"os"

	"github.com/akive/xallet/backend/internal/runtime"
)

func main() {
	port := envOr("PORT", "8090")
	bind := envOr("XALLET_BIND", net.JoinHostPort("127.0.0.1", port))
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
	supervisor.ReconcileProcesses()
	server := runtime.NewServer(host, catalog, store, supervisor)
	hostName, _, splitErr := net.SplitHostPort(bind)
	if splitErr != nil {
		log.Fatalf("invalid XALLET_BIND: %v", splitErr)
	}
	if ip := net.ParseIP(hostName); hostName != "localhost" && (ip == nil || !ip.IsLoopback()) {
		if err := server.RequireAdminToken(os.Getenv("XALLET_ADMIN_TOKEN")); err != nil {
			log.Fatal(err)
		}
	}
	if controlPlane := store.ControlPlane(); controlPlane != nil {
		defer controlPlane.Close()
		controlPlane.StartWorker()
	}

	log.Printf("xalletd listening on %s for host=%s root=%s state=%s\n", bind, host, root, statePath)
	if err := http.ListenAndServe(bind, server.Routes()); err != nil {
		log.Fatalf("xalletd server error: %v", err)
	}
}

func envOr(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}
