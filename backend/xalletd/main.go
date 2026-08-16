package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/akive/xallet/backend/internal/runtime"
)

func main() {
	port := envOr("PORT", "8090")
	bind := envOr("XALLET_BIND", net.JoinHostPort("127.0.0.1", port))
	root := envOr("XALLET_ROOT", ".")
	host := runtime.HostKind(envOr("XALLET_HOST_KIND", string(runtime.HostDesktop)))
	statePath := envOr("XALLET_STATE_PATH", runtime.DefaultStatePath(root))
	stateBackend, err := runtime.ParseStateBackend(envOr("XALLET_STATE_BACKEND", string(runtime.StateBackendFS)))
	if err != nil {
		log.Fatalf("state backend: %v", err)
	}

	registrySource, err := runtime.NewRegistrySourceFromEnv(root)
	if err != nil {
		log.Fatalf("configure registry source: %v", err)
	}
	catalog, err := runtime.NewCatalogFromSource(context.Background(), registrySource)
	if err != nil {
		log.Fatalf("load registry catalog from %s: %v", registrySource.Description(), err)
	}
	store, err := runtime.NewStoreWithBackend(host, catalog, statePath, stateBackend)
	if err != nil {
		log.Fatalf("load runtime state: %v", err)
	}
	supervisor := runtime.NewSupervisor(root, host, store, nil)
	if err := supervisor.ConfigurePlugins(context.Background(), root, catalog.PluginEntries()); err != nil {
		log.Fatalf("configure plugins: %v", err)
	}
	vmAdapters, vmAdaptersErr := runtime.ParseVMAdapters(envOr("XALLET_VM_ADAPTERS", "qemu,vz"))
	if vmAdaptersErr != nil {
		log.Fatalf("vm adapters: %v", vmAdaptersErr)
	}
	supervisor.ConfigureVMAdapters(vmAdapters...)
	supervisor.ReconcileProcesses()
	supervisor.ReconcileVirtualMachines()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	supervisor.StartReconciler(ctx, catalog, 0)
	server := runtime.NewServer(host, catalog, store, supervisor)
	reconcileContext, cancelReconcile := context.WithTimeout(ctx, 2*time.Minute)
	for _, reconcileErr := range server.ReconcileOCIDisplaySessions(reconcileContext) {
		log.Printf("display session recovery: %v", reconcileErr)
	}
	cancelReconcile()
	hostName, bindPort, splitErr := net.SplitHostPort(bind)
	if splitErr != nil {
		log.Fatalf("invalid XALLET_BIND: %v", splitErr)
	}
	advertiseHost := envOr("XALLET_ADVERTISE_HOST", hostName)
	if advertiseHost == "" || advertiseHost == "0.0.0.0" || advertiseHost == "::" {
		advertiseHost = "127.0.0.1"
	}
	tlsCertFile := os.Getenv("XALLET_TLS_CERT_FILE")
	tlsKeyFile := os.Getenv("XALLET_TLS_KEY_FILE")
	if (tlsCertFile == "") != (tlsKeyFile == "") {
		log.Fatal("XALLET_TLS_CERT_FILE and XALLET_TLS_KEY_FILE must be configured together")
	}
	advertiseScheme := "http"
	if tlsCertFile != "" {
		advertiseScheme = "https"
	}
	supervisor.SetEndpointAdvertiseHost(advertiseHost)
	server.SetControlAdvertiseURL(envOr(
		"XALLET_ADVERTISE_URL",
		advertiseScheme+"://"+net.JoinHostPort(advertiseHost, bindPort),
	))
	if ip := net.ParseIP(hostName); hostName != "localhost" && (ip == nil || !ip.IsLoopback()) {
		if err := server.RequireAdminToken(os.Getenv("XALLET_ADMIN_TOKEN")); err != nil {
			log.Fatal(err)
		}
	}
	if controlPlane := store.ControlPlane(); controlPlane != nil {
		defer controlPlane.Close()
		publishRuntimeInventory := func() {
			if _, entityErr := controlPlane.GetEntity(); entityErr != nil {
				return
			}
			publishContext, cancelPublish := context.WithTimeout(ctx, 15*time.Second)
			defer cancelPublish()
			if _, publishErr := server.PublishLocalRuntimeInventory(publishContext); publishErr != nil {
				log.Printf("publish local runtime inventory: %v", publishErr)
			}
		}
		publishRuntimeInventory()
		go func() {
			ticker := time.NewTicker(time.Minute)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					publishRuntimeInventory()
				}
			}
		}()
		controlPlane.StartWorker()
	}

	log.Printf("xalletd listening on %s for host=%s root=%s state=%s\n", bind, host, root, statePath)
	httpServer := &http.Server{
		Addr:              bind,
		Handler:           server.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownContext, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownContext)
	}()
	var serveErr error
	if tlsCertFile != "" {
		serveErr = httpServer.ListenAndServeTLS(tlsCertFile, tlsKeyFile)
	} else {
		serveErr = httpServer.ListenAndServe()
	}
	if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
		log.Fatalf("xalletd server error: %v", serveErr)
	}
}

func envOr(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}
