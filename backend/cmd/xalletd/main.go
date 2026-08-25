package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	webvieworganizer "github.com/akive/xallet/backend/components/organizers/webview-organizer"
	"github.com/akive/xallet/backend/internal/runtime"
	webviewprotocol "github.com/akive/xallet/backend/protocol/webview"
)

func main() {
	runtime.SetWebviewFallbackFactory(func(ctx context.Context, adapter, address string, options json.RawMessage) (webviewprotocol.Controller, error) {
		return webvieworganizer.AttachController(ctx, webviewprotocol.Request{
			Protocol: webviewprotocol.Version, RequestID: "fallback:" + adapter,
			Operation: webviewprotocol.OperationAttach, SessionID: "fallback:" + adapter,
			Adapter: adapter, Address: address, Options: options,
		})
	})
	port := envOr("PORT", "8090")
	bind := envOr("XALLET_BIND", net.JoinHostPort("127.0.0.1", port))
	root := envOr("XALLET_ROOT", ".")
	dataRoot := strings.TrimSpace(os.Getenv("XALLET_DATA_ROOT"))
	if dataRoot == "" {
		// An explicit source root denotes a development or managed install and
		// keeps its state beside that root. A plain installed daemon uses the
		// canonical per-user data directory instead.
		if _, rootConfigured := os.LookupEnv("XALLET_ROOT"); rootConfigured {
			dataRoot = root
		} else {
			dataRoot = runtime.DefaultDataRoot()
		}
	}
	host := runtime.HostKind(envOr("XALLET_HOST_KIND", string(runtime.HostDesktop)))
	statePath := envOr("XALLET_STATE_PATH", runtime.DefaultStatePath(dataRoot))
	runtimeLease, err := runtime.AcquireRuntimeLease(dataRoot, bind, statePath)
	if err != nil {
		log.Fatalf("acquire xallet runtime: %v", err)
	}
	defer runtimeLease.Close()
	stateBackend, err := runtime.ParseStateBackend(envOr("XALLET_STATE_BACKEND", string(runtime.StateBackendFS)))
	if err != nil {
		log.Fatalf("state backend: %v", err)
	}
	var databaseMigrator runtime.DatabaseMigrator
	if stateBackend != runtime.StateBackendMemory && statePath != "" {
		migrator, migratorErr := runtime.NewProcessDatabaseMigrator(root)
		if migratorErr != nil {
			log.Fatalf("configure database migration Worker: %v", migratorErr)
		}
		databaseMigrator = migrator
	}

	registrySource, err := runtime.NewRegistrySourceFromEnv(root)
	if err != nil {
		log.Fatalf("configure registry source: %v", err)
	}
	catalog, err := runtime.NewCatalogFromSource(context.Background(), registrySource)
	if err != nil {
		log.Fatalf("load registry catalog from %s: %v", registrySource.Description(), err)
	}
	composition, err := runtime.LoadRuntimeComposition(root)
	if err != nil {
		log.Fatalf("load runtime composition: %v", err)
	}
	keyStore := runtime.PlatformNodeKeyStore(statePath)
	switch strings.ToLower(strings.TrimSpace(os.Getenv("XALLET_NODE_KEY_PROVIDER"))) {
	case "", "platform":
	case "file", "file-development":
		keyStore = runtime.DevelopmentNodeKeyStore(statePath)
	default:
		log.Fatalf("unsupported XALLET_NODE_KEY_PROVIDER %q", os.Getenv("XALLET_NODE_KEY_PROVIDER"))
	}
	store, err := runtime.NewStoreWithBackendAndNodeKeyStoreAndMigrator(host, catalog, statePath, stateBackend, keyStore, databaseMigrator)
	if err != nil {
		log.Fatalf("load runtime state: %v", err)
	}
	if !composition.Enabled() {
		if persistedComposition, found := store.DesiredRuntimeComposition(); found {
			composition = persistedComposition
		}
	}
	activePlugins, err := catalog.PluginEntriesForComposition(composition)
	if err != nil {
		log.Fatalf("resolve runtime composition: %v", err)
	}
	if identity, identityErr := store.LocalIdentity(); identityErr == nil {
		if descriptorErr := runtimeLease.SetNodeID(identity.NodeID); descriptorErr != nil {
			log.Printf("publish xallet runtime node identity: %v", descriptorErr)
		}
	}
	supervisor := runtime.NewSupervisor(root, host, store, nil)
	if err := supervisor.ConfigurePlugins(context.Background(), root, activePlugins); err != nil {
		log.Fatalf("configure plugins: %v", err)
	}
	vmAdapters, vmAdaptersErr := runtime.ParseVMAdapters(envOr("XALLET_VM_ADAPTERS", "qemu,vz"))
	if vmAdaptersErr != nil {
		log.Fatalf("vm adapters: %v", vmAdaptersErr)
	}
	supervisor.ConfigureVMAdapters(vmAdapters...)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	server := runtime.NewServer(host, catalog, store, supervisor)
	server.SetRuntimeComposition(composition, activePlugins)
	if rpID := strings.TrimSpace(os.Getenv("XALLET_PASSKEY_RP_ID")); rpID != "" {
		origins := strings.Split(os.Getenv("XALLET_PASSKEY_ORIGINS"), ",")
		server.SetPasskeyRelyingParty(rpID, origins...)
	}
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
	bootstrapPath := os.Getenv("XALLET_GUEST_ENROLLMENT_FILE")
	if bootstrapPath == "" {
		if _, statErr := os.Stat(runtime.QEMUGuestEnrollmentFirmwarePath); statErr == nil {
			bootstrapPath = runtime.QEMUGuestEnrollmentFirmwarePath
		}
	}
	if bootstrapPath != "" {
		bootstrapBody, readErr := os.ReadFile(bootstrapPath)
		if readErr != nil {
			log.Fatalf("read guest enrollment bootstrap: %v", readErr)
		}
		bootstrap, parseErr := runtime.ParseGuestEnrollmentBootstrap(bootstrapBody)
		if parseErr != nil {
			log.Fatalf("parse guest enrollment bootstrap: %v", parseErr)
		}
		enrollmentContext, cancelEnrollment := context.WithTimeout(ctx, 30*time.Second)
		_, enrollmentErr := server.ClaimGuestEnrollment(enrollmentContext, bootstrap)
		cancelEnrollment()
		if enrollmentErr != nil {
			log.Fatalf("claim guest enrollment: %v", enrollmentErr)
		}
		if removeErr := os.Remove(bootstrapPath); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			log.Printf("remove consumed guest enrollment bootstrap: %v", removeErr)
		}
	}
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
	// Reconciliation begins only after the control URL is known. A QEMU guest
	// launched during recovery can then receive its one-time enrollment
	// bootstrap before the VM process starts.
	supervisor.ReconcileProcesses()
	supervisor.ReconcileVirtualMachines()
	supervisor.StartReconciler(ctx, catalog, 0)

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
		if shutdownErr := supervisor.Shutdown(shutdownContext); shutdownErr != nil {
			log.Printf("stop Package processes: %v", shutdownErr)
		}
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
