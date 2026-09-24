package runtime

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	extensionhost "github.com/akive/xallet/backend/extensions/host"
	"github.com/akive/xallet/backend/internal/display"
	packagekernel "github.com/akive/xallet/backend/kernel"
	extension "github.com/akive/xallet/backend/protocol/extension"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	transportipc "github.com/akive/xallet/backend/transport/ipc"
	"github.com/go-webauthn/webauthn/protocol"
)

type Server struct {
	host                       HostKind
	catalog                    Catalog
	store                      *Store
	controlEvents              packagekernel.ControlEventStore
	supervisor                 *Supervisor
	engines                    *EngineRegistry
	planner                    PocketPlanner
	containerEngines           *ContainerEngineRegistry
	pocketController           *PocketController
	controlAdvertiseURL        string
	ingressCounter             uint64
	ingressTransport           http.RoundTripper
	adminToken                 string
	requireAdmin               bool
	passkeyRPID                string
	passkeyOrigins             []string
	surfaceRuntime             *DisplaySurfaceRuntime
	surfaceMu                  sync.Mutex
	surfaces                   map[string]*DisplaySurfaceHandle
	surfaceAccess              map[string]display.AccessGrantReferences
	displayArtifactDir         string
	artifactMu                 sync.Mutex
	displayArtifacts           map[string]displayArtifactRecord
	viewerMu                   sync.Mutex
	displayViewers             map[string]display.ViewerSession
	displayViewerCredentials   map[string]displayViewerCredential
	displayWebRTCProvider      WebRTCSignalingProvider
	signalingMu                sync.Mutex
	signalingQueues            map[string][]display.WebRTCSignalingMessage
	displayRateMu              sync.Mutex
	displayRate                map[string]displayRateWindow
	recordingMu                sync.Mutex
	displayRecordings          map[string]displayRecordingRecord
	displayProviderHTTPClient  *http.Client
	displayProviderWait        func(context.Context, string) error
	interfacePlugins           []InterfacePlugin
	interfaceMu                sync.Mutex
	baseInterfacePlugins       []InterfacePlugin
	baseInterfacesCaptured     bool
	interfaceRouter            http.Handler
	externalInterfaceIDs       map[string]struct{}
	interfaceFacadeMu          sync.Mutex
	interfaceFacadeServer      *transportipc.PluginServer
	interfaceFacadeDone        chan error
	composition                RuntimeComposition
	activePluginEntries        []PluginManifest
	extensionHost              *extensionhost.Registry
	compiledExtensionFactories map[string]CompiledExtensionFactory
	compiledExtensionFactoryMu sync.RWMutex
	activeExtensionSelections  []extension.Selection
	extensionStatusMu          sync.Mutex
	extensionLifecycleWarnings []string
	compositionMu              sync.RWMutex
}

// CompiledExtensionFactory binds a registry-declared driver to a trusted
// compiled-in contribution. Registry IDs remain data; only an explicitly
// registered driver can link code into the Kernel.
type CompiledExtensionFactory func(context.Context, ExtensionManifest, extension.Selection) (extensionhost.Factory, error)

// StartInterfaceFacade starts the private host callback socket used by
// process-backed Interface Packages. The socket is local to this daemon and
// is never mounted on the public HTTP listener.
func (s *Server) StartInterfaceFacade(ctx context.Context) error {
	if s == nil || s.supervisor == nil {
		return errors.New("Interface facade requires a configured supervisor")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	s.interfaceFacadeMu.Lock()
	defer s.interfaceFacadeMu.Unlock()
	if s.interfaceFacadeServer != nil {
		return nil
	}
	endpoint, err := packageIPCEndpoint(s.supervisor.ipcRoot, "interface-facade")
	if err != nil {
		return err
	}
	if err := preparePackageEndpoint(ctx, endpoint); err != nil {
		return fmt.Errorf("prepare Interface host facade: %w", err)
	}
	server, err := transportipc.NewPluginServer(endpoint, s.handleInterfaceFacadeRequest)
	if err != nil {
		return fmt.Errorf("start Interface host facade: %w", err)
	}
	done := make(chan error, 1)
	s.interfaceFacadeServer = server
	s.interfaceFacadeDone = done
	go func() { done <- server.Serve(ctx) }()
	return nil
}

// StopInterfaceFacade closes the private host callback socket and waits for
// its serve loop, so no external Interface Package can outlive xalletd.
func (s *Server) StopInterfaceFacade(ctx context.Context) error {
	if s == nil {
		return nil
	}
	s.interfaceFacadeMu.Lock()
	server, done := s.interfaceFacadeServer, s.interfaceFacadeDone
	s.interfaceFacadeServer, s.interfaceFacadeDone = nil, nil
	s.interfaceFacadeMu.Unlock()
	if server == nil {
		return nil
	}
	closeErr := server.Close()
	if done == nil {
		return closeErr
	}
	if ctx == nil {
		ctx = context.Background()
	}
	select {
	case serveErr := <-done:
		if closeErr != nil {
			return closeErr
		}
		return serveErr
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Server) RequireAdminToken(token string) error {
	if strings.TrimSpace(token) == "" {
		return errors.New("XALLET_ADMIN_TOKEN is required for a non-loopback bind")
	}
	s.adminToken, s.requireAdmin = token, true
	return nil
}

func NewServer(host HostKind, catalog Catalog, store *Store, supervisor *Supervisor) *Server {
	if store != nil && store.ControlPlane() != nil && supervisor != nil {
		store.ControlPlane().SetBuilderPackageObserver(supervisor.ObserveBuilderPackages)
		store.ControlPlane().SetPackageObserver(supervisor.ObservePackageInventory)
		store.ControlPlane().SetComputerPackageObserver(supervisor.ObserveComputer)
		store.ControlPlane().SetInstallerPackageObserver(supervisor.ObserveInstallerManagerPackages)
		store.ControlPlane().SetOCIPackageObserver(supervisor.ObserveOCIPackages)
		store.ControlPlane().SetVirtualizerPackageObserver(supervisor.ObserveVirtualizerPackages)
		store.ControlPlane().SetComputerProcessPackageObserver(supervisor.ObserveComputerProcesses)
		store.ControlPlane().SetDisplayPackageObserver(supervisor.ObserveHostDisplay)
		store.ControlPlane().SetPacketPackageObserver(supervisor.ObserveComputerPackets)
	}
	surfaceRuntime := NewDisplaySurfaceRuntime(store, supervisor)
	if supervisor != nil {
		surfaceRuntime.SetNativeDisplayAdapter(supervisor.NativeDisplayAdapter())
	}
	interfaces := []InterfacePlugin{NewV1InterfacePlugin(), NewLegacyAPIPlugin(), NewRegistryInterfacePlugin(), NewControlPlaneInterfacePlugin(), NewRuntimeInterfacePlugin(), NewStorageInterfacePlugin(), NewDisplayInterfacePlugin(), NewLinkInterfacePlugin()}
	// Production registries declare the v1 API as a platform extension. Keep
	// the direct value only for intentionally minimal embedded/test catalogs
	// that have no extension declaration at all.
	if _, declared := catalog.Extension("xallet.io/api-v1"); declared {
		interfaces = nil
	}
	server := &Server{
		host:                       host,
		catalog:                    catalog,
		store:                      store,
		controlEvents:              store,
		supervisor:                 supervisor,
		engines:                    supervisor.engines,
		containerEngines:           supervisor.containerEngines,
		pocketController:           supervisor.pocketController,
		ingressTransport:           http.DefaultTransport,
		surfaceRuntime:             surfaceRuntime,
		surfaces:                   map[string]*DisplaySurfaceHandle{},
		surfaceAccess:              map[string]display.AccessGrantReferences{},
		displayArtifactDir:         filepath.Join(os.TempDir(), "xallet-artifacts"),
		displayArtifacts:           map[string]displayArtifactRecord{},
		displayViewers:             map[string]display.ViewerSession{},
		displayViewerCredentials:   map[string]displayViewerCredential{},
		signalingQueues:            map[string][]display.WebRTCSignalingMessage{},
		displayRate:                map[string]displayRateWindow{},
		displayRecordings:          map[string]displayRecordingRecord{},
		interfacePlugins:           interfaces,
		externalInterfaceIDs:       map[string]struct{}{},
		activePluginEntries:        catalog.PluginEntries(),
		compiledExtensionFactories: defaultCompiledExtensionFactories(),
		passkeyRPID:                "localhost",
		passkeyOrigins:             []string{"http://localhost:8090"},
	}
	server.extensionHost = extensionhost.New(serverExtensionAdmission{server: server})
	return server
}

// RegisterCompiledExtensionFactory adds a trusted compiled-in driver before
// a composition is applied. The registry manifest selects the driver; it does
// not select an arbitrary Go symbol or package ID. Registration is intended
// for the Kernel distribution and embedding test hosts, not remote callers.
func (s *Server) RegisterCompiledExtensionFactory(driver string, factory CompiledExtensionFactory) error {
	if s == nil {
		return errors.New("extension host is unavailable")
	}
	driver = strings.TrimSpace(driver)
	if driver == "" || factory == nil {
		return errors.New("compiled extension driver and factory are required")
	}
	s.compiledExtensionFactoryMu.Lock()
	defer s.compiledExtensionFactoryMu.Unlock()
	if s.compiledExtensionFactories == nil {
		s.compiledExtensionFactories = map[string]CompiledExtensionFactory{}
	}
	if _, exists := s.compiledExtensionFactories[driver]; exists {
		return fmt.Errorf("compiled extension driver %q is already registered", driver)
	}
	s.compiledExtensionFactories[driver] = factory
	return nil
}

// SetRuntimeComposition records the resolved Package composition used by this
// daemon. The active plugin list is kept separate from the registry so clients
// can distinguish available Packages from active Packages.
func (s *Server) SetRuntimeComposition(composition RuntimeComposition, active []PluginManifest) {
	s.compositionMu.Lock()
	defer s.compositionMu.Unlock()
	s.composition = composition
	s.activePluginEntries = append([]PluginManifest(nil), active...)
	if s.store != nil && s.store.ControlPlane() != nil {
		s.store.ControlPlane().SetObservationPackagePolicies(composition, active)
		s.store.ControlPlane().SetBuilderPackageFallback(!composition.Configured)
		s.store.ControlPlane().SetComputerPackageFallback(!composition.Configured)
		s.store.ControlPlane().SetInstallerPackageFallback(!composition.Configured)
		s.store.ControlPlane().SetOCIPackageFallback(!composition.Configured)
		s.store.ControlPlane().SetVirtualizerPackageFallback(!composition.Configured)
		s.store.ControlPlane().SetComputerProcessPackageFallback(!composition.Configured)
		s.store.ControlPlane().SetDisplayPackageFallback(!composition.Configured)
	}
	if s.supervisor != nil {
		s.supervisor.SetCompositionConfigured(composition.Configured)
		s.supervisor.SetShellPackageFallback(!composition.Configured)
		s.supervisor.SetScriptPackageFallback(!composition.Configured)
		s.supervisor.SetVirtualizerPackageFallback(!composition.Configured)
		s.supervisor.SetProcessPackageFallback(!composition.Configured)
		s.supervisor.SetWebviewPackageFallback(!composition.Configured)
		s.supervisor.SetComputerPackageFallback(!composition.Configured)
		s.supervisor.SetFilesystemPackageFallback(!composition.Configured)
		s.supervisor.SetFilesystemVolumePackageFallback(!composition.Configured)
		s.supervisor.SetDriveMountPackageFallback(!composition.Configured)
		s.supervisor.SetDisplayPackageFallback(!composition.Configured)
		s.supervisor.SetInteractionEnginePackageFallback(!composition.Configured)
		s.supervisor.SetInstallerPackageFallback(!composition.Configured)
		s.supervisor.SetOCIPackageFallback(!composition.Configured)
		s.supervisor.SetNetworkPackageFallback(!composition.Configured)
	}
	if s.surfaceRuntime != nil {
		if s.supervisor != nil {
			s.surfaceRuntime.SetNativeDisplayAdapter(s.supervisor.NativeDisplayAdapter())
		}
		s.surfaceRuntime.SetNativeDisplayFallback(!composition.Configured)
	}
	s.syncExternalInterfacePackages(active)
}

func (s *Server) RuntimeComposition() RuntimeComposition {
	s.compositionMu.RLock()
	defer s.compositionMu.RUnlock()
	return cloneRuntimeComposition(s.composition)
}

func (s *Server) activePluginManifests() []PluginManifest {
	s.compositionMu.RLock()
	defer s.compositionMu.RUnlock()
	result := make([]PluginManifest, len(s.activePluginEntries))
	for index, manifest := range s.activePluginEntries {
		result[index] = clonePluginManifest(manifest)
	}
	return result
}

// ApplyRuntimeComposition resolves and applies a new Package composition,
// then persists its desired state. The mutex serializes operator mutations so
// revision checks and Package lifecycle changes are one control-plane action.
func (s *Server) ApplyRuntimeComposition(ctx context.Context, mutation RuntimeCompositionMutation) (RuntimeComposition, []PluginManifest, error) {
	composition := mutation.Composition
	composition.Configured = true
	if err := validateRuntimeComposition(composition); err != nil {
		return RuntimeComposition{}, nil, err
	}
	if strings.TrimSpace(composition.ID) == "" {
		return RuntimeComposition{}, nil, errors.New("runtime composition id is required")
	}
	s.compositionMu.Lock()
	defer s.compositionMu.Unlock()
	if mutation.ExpectedRevision != nil {
		currentRevision := uint64(0)
		if current, found := s.store.DesiredRuntimeComposition(); found {
			currentRevision = current.Revision
		}
		if *mutation.ExpectedRevision != currentRevision {
			return RuntimeComposition{}, nil, fmt.Errorf("%w: expected %d, current %d", ErrRuntimeCompositionConflict, *mutation.ExpectedRevision, currentRevision)
		}
	}
	currentRevision := uint64(0)
	if current, found := s.store.DesiredRuntimeComposition(); found {
		currentRevision = current.Revision
	}
	if err := s.store.PrepareRuntimeCompositionTransition(composition, currentRevision); err != nil {
		return RuntimeComposition{}, nil, err
	}
	transitionPrepared := true
	defer func() {
		if transitionPrepared {
			if abortErr := s.store.AbortRuntimeCompositionTransition(); abortErr != nil {
				s.recordExtensionLifecycleWarning(abortErr)
			}
		}
	}()
	active, err := s.catalog.PluginEntriesForComposition(composition)
	if err != nil {
		return RuntimeComposition{}, nil, err
	}
	if _, err := s.extensionRegistrations(ctx, composition); err != nil {
		return RuntimeComposition{}, nil, err
	}
	preparedExtensions, err := s.prepareRuntimeExtensions(ctx, composition)
	if err != nil {
		return RuntimeComposition{}, nil, err
	}
	extensionsCommitted := false
	defer func() {
		if !extensionsCommitted {
			recoveryCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
			if abortErr := preparedExtensions.Abort(recoveryCtx); abortErr != nil {
				s.recordExtensionLifecycleWarning(abortErr)
			}
			cancel()
		}
	}()
	var accepted RuntimeComposition
	if err := s.supervisor.applyPluginComposition(ctx, active, func() error {
		var persistErr error
		accepted, persistErr = s.store.CommitRuntimeCompositionTransition(composition, currentRevision)
		if persistErr != nil {
			return persistErr
		}
		if commitErr := preparedExtensions.Commit(ctx); commitErr != nil {
			s.recordExtensionLifecycleWarning(commitErr)
		}
		extensionsCommitted = true
		s.activeExtensionSelections = cloneExtensionSelections(composition.Extensions)
		if len(composition.Extensions) > 0 {
			if err := s.publishExtensionHTTP(); err != nil {
				return err
			}
		}
		return persistErr
	}); err != nil {
		return RuntimeComposition{}, nil, err
	}
	s.composition = accepted
	s.activePluginEntries = append([]PluginManifest(nil), active...)
	if s.store != nil && s.store.ControlPlane() != nil {
		s.store.ControlPlane().SetObservationPackagePolicies(accepted, active)
		s.store.ControlPlane().SetBuilderPackageFallback(!accepted.Configured)
		s.store.ControlPlane().SetComputerPackageFallback(!accepted.Configured)
		s.store.ControlPlane().SetInstallerPackageFallback(!accepted.Configured)
		s.store.ControlPlane().SetOCIPackageFallback(!accepted.Configured)
		s.store.ControlPlane().SetVirtualizerPackageFallback(!accepted.Configured)
		s.store.ControlPlane().SetComputerProcessPackageFallback(!accepted.Configured)
		s.store.ControlPlane().SetDisplayPackageFallback(!accepted.Configured)
	}
	if s.supervisor != nil {
		s.supervisor.SetCompositionConfigured(accepted.Configured)
		s.supervisor.SetShellPackageFallback(!accepted.Configured)
		s.supervisor.SetScriptPackageFallback(!accepted.Configured)
		s.supervisor.SetVirtualizerPackageFallback(!accepted.Configured)
		s.supervisor.SetProcessPackageFallback(!accepted.Configured)
		s.supervisor.SetWebviewPackageFallback(!accepted.Configured)
		s.supervisor.SetComputerPackageFallback(!accepted.Configured)
		s.supervisor.SetFilesystemPackageFallback(!accepted.Configured)
		s.supervisor.SetFilesystemVolumePackageFallback(!accepted.Configured)
		s.supervisor.SetDriveMountPackageFallback(!accepted.Configured)
		s.supervisor.SetDisplayPackageFallback(!accepted.Configured)
		s.supervisor.SetInteractionEnginePackageFallback(!accepted.Configured)
		s.supervisor.SetInstallerPackageFallback(!accepted.Configured)
		s.supervisor.SetOCIPackageFallback(!accepted.Configured)
		s.supervisor.SetNetworkPackageFallback(!accepted.Configured)
	}
	if s.surfaceRuntime != nil {
		if s.supervisor != nil {
			s.surfaceRuntime.SetNativeDisplayAdapter(s.supervisor.NativeDisplayAdapter())
		}
		s.surfaceRuntime.SetNativeDisplayFallback(!accepted.Configured)
	}
	if len(accepted.Extensions) == 0 {
		s.syncExternalInterfacePackages(active)
	} else if err := s.publishExtensionHTTP(); err != nil {
		return RuntimeComposition{}, nil, err
	}
	if err := s.store.FinalizeRuntimeCompositionTransition(); err != nil {
		// The durable desired state is already safe. Leave the marker in place so
		// the next daemon startup can clear it without changing the selection.
		s.recordExtensionLifecycleWarning(err)
	}
	transitionPrepared = false
	return cloneRuntimeComposition(accepted), append([]PluginManifest(nil), active...), nil
}

// SetPasskeyRelyingParty configures the self-hosted WebAuthn origin used for
// Profile Identity credentials. The default serves a local xalletd at
// http://localhost:8090; remote hosts must supply their HTTPS origin.
func (s *Server) SetPasskeyRelyingParty(id string, origins ...string) {
	id = strings.TrimSpace(id)
	if id == "" || len(origins) == 0 {
		return
	}
	values := make([]string, 0, len(origins))
	for _, origin := range origins {
		if origin = strings.TrimSpace(origin); origin != "" {
			values = append(values, origin)
		}
	}
	if len(values) == 0 {
		return
	}
	s.passkeyRPID, s.passkeyOrigins = id, values
}

func (s *Server) passkeyAuthenticatorSelection() protocol.AuthenticatorSelection {
	return protocol.AuthenticatorSelection{ResidentKey: protocol.ResidentKeyRequirementRequired, RequireResidentKey: protocol.ResidentKeyRequired(), UserVerification: protocol.VerificationRequired}
}

// SetWebRTCSignalingProvider registers the provider used for WebRTC media
// negotiation. A nil provider restores the local signaling queue fallback.
func (s *Server) SetWebRTCSignalingProvider(provider WebRTCSignalingProvider) {
	s.viewerMu.Lock()
	s.displayWebRTCProvider = provider
	s.viewerMu.Unlock()
}

func (s *Server) SetContainerEngines(engines *ContainerEngineRegistry) {
	if engines == nil {
		engines = NewContainerEngineRegistry()
	}
	s.containerEngines = engines
	s.supervisor.SetOCIRuntime(s.engines, engines)
	s.pocketController = s.supervisor.pocketController
}

func (s *Server) SetControlAdvertiseURL(value string) {
	s.controlAdvertiseURL = strings.TrimRight(strings.TrimSpace(value), "/")
	s.supervisor.SetGuestEnrollmentURL(s.controlAdvertiseURL)
}

// SetInterfacePlugins selects the public interfaces this daemon exposes. It
// also updates an existing router. An empty selection is valid for an embedded
// host that supplies its own interface.
func (s *Server) SetInterfacePlugins(plugins ...InterfacePlugin) {
	s.interfaceMu.Lock()
	defer s.interfaceMu.Unlock()
	s.baseInterfacePlugins = append([]InterfacePlugin(nil), plugins...)
	s.baseInterfacesCaptured = true
	s.interfacePlugins = append([]InterfacePlugin(nil), plugins...)
	s.externalInterfaceIDs = map[string]struct{}{}
	s.interfaceRouter = nil
}

// syncExternalInterfacePackages attaches registry-selected HTTP Interface
// Packages to the host router. The selected Package must already be running
// in the Supervisor; provider registration and lifecycle remain kernel-owned.
// A manifest without config.prefix is not an HTTP Interface Package (for
// example ACP), so it is left available through the normal Package boundary.
func (s *Server) syncExternalInterfacePackages(manifests []PluginManifest) {
	if s == nil || s.supervisor == nil || s.supervisor.plugins == nil {
		return
	}
	external := make([]InterfacePlugin, 0)
	externalPrefixes := make(map[string]struct{})
	ids := make(map[string]struct{})
	for _, manifest := range manifests {
		if !containsPluginKind(manifest.Kinds, pluginprotocol.KindInterface) {
			continue
		}
		process, ok := s.supervisor.plugins.Get(manifest.ID)
		if !ok {
			continue
		}
		processPlugin, ok := process.(*ProcessPlugin)
		if !ok {
			continue
		}
		interfacePlugin, err := newProcessInterfacePlugin(manifest, processPlugin)
		if err != nil {
			continue
		}
		external = append(external, interfacePlugin)
		ids[interfacePlugin.Descriptor().ID] = struct{}{}
		externalPrefixes[interfacePlugin.Descriptor().Prefix] = struct{}{}
	}
	s.replaceExternalInterfaces(external, externalPrefixes, ids)
}

func (s *Server) replaceExternalInterfaces(external []InterfacePlugin, externalPrefixes map[string]struct{}, ids map[string]struct{}) {
	s.interfaceMu.Lock()
	defer s.interfaceMu.Unlock()
	if !s.baseInterfacesCaptured {
		s.baseInterfacePlugins = append([]InterfacePlugin(nil), s.interfacePlugins...)
		s.baseInterfacesCaptured = true
	}
	keep := make([]InterfacePlugin, 0, len(s.baseInterfacePlugins)+len(external))
	for _, selected := range s.baseInterfacePlugins {
		if selected == nil {
			continue
		}
		if _, replaced := externalPrefixes[selected.Descriptor().Prefix]; replaced {
			continue
		}
		keep = append(keep, selected)
	}
	keep = append(keep, external...)
	s.interfacePlugins = keep
	s.externalInterfaceIDs = ids
	s.interfaceRouter = nil
}

// InterfacePlugins returns the descriptors of the selected public interfaces.
func (s *Server) InterfacePlugins() []InterfacePluginDescriptor {
	s.interfaceMu.Lock()
	defer s.interfaceMu.Unlock()
	descriptors := make([]InterfacePluginDescriptor, 0, len(s.interfacePlugins))
	for _, plugin := range s.interfacePlugins {
		if plugin != nil {
			descriptors = append(descriptors, plugin.Descriptor())
		}
	}
	return descriptors
}

func (s *Server) Routes() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.currentInterfaceRouter().ServeHTTP(w, r)
	})
}

// Take an immutable router snapshot, releasing the lock before handlers run.
// A composition action may itself change the selection while serving a request.
func (s *Server) currentInterfaceRouter() http.Handler {
	s.interfaceMu.Lock()
	defer s.interfaceMu.Unlock()
	if s.interfaceRouter == nil {
		s.interfaceRouter = s.buildInterfaceRouter()
	}
	return s.interfaceRouter
}

func (s *Server) buildInterfaceRouter() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.handleHealth)
	mux.HandleFunc("/.well-known/xallet-node", s.handleDiscovery)
	// The peer gateway is core transport, not a presentation interface. Its
	// requests authenticate with a route-scoped peer signature instead of an
	// operator token.
	mux.HandleFunc("/api/peer-gateway/", s.handlePeerGateway)
	facade := serverInterfaceFacade{server: s}
	for _, plugin := range s.interfacePlugins {
		if plugin == nil {
			continue
		}
		for _, route := range plugin.Routes(facade) {
			if route.Pattern == "" || route.Handler == nil {
				continue
			}
			handler := route.Handler
			if _, external := s.externalInterfaceIDs[plugin.Descriptor().ID]; external {
				handler = s.withExternalInterfaceAuth(plugin.Descriptor().Prefix, handler)
			}
			mux.Handle(route.Pattern, handler)
		}
	}
	return withCORS(s.withControlAuth(mux))
}

// External presentation routes have no implicit exemption for peer transport
// paths. Those protocols authenticate at their separate kernel boundaries.
func (s *Server) withExternalInterfaceAuth(prefix string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bootstrap := prefix == "/v1" && isPasskeyAuthenticationPath(r.URL.Path)
		if s.requireAdmin && !bootstrap && !s.hasControlAuthorization(r) {
			http.Error(w, "admin authorization required", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) withControlAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Remote load commands are authenticated by their signed payload and
		// placement revision in the Load Interface Package. They must remain
		// reachable by a paired host even when the local gateway requires an
		// admin token for ordinary control-plane mutations.
		if r.Method == http.MethodPost && (r.URL.Path == "/api/loads" || r.URL.Path == "/api/loads/exec") {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method == http.MethodPost && isWorkerHandoffPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		// Guest enrollment claims and the first signed inventory report use a
		// one-time claim or the admitted guest node key, respectively.
		if r.Method == http.MethodPost && (r.URL.Path == "/api/pairing/claim" || isGuestEnrollmentInventoryPath(r.URL)) {
			next.ServeHTTP(w, r)
			return
		}
		// A Nearby receiver confirms a snapshot hand-off with its own node
		// signature. It cannot use this narrow callback to mutate any other
		// volume or handoff state.
		if r.Method == http.MethodPost && (isSnapshotHandoffReceiptPath(r.URL.Path) || isSnapshotHandoffAttestationPath(r.URL.Path)) {
			next.ServeHTTP(w, r)
			return
		}
		// Peer gateway requests are authorized inside handlePeerGateway with a
		// trusted-Main-peer signature bound to one live route lease.
		if isPeerGatewayPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		if s.requireAdmin && isControlPlanePath(r.URL.Path) && !isPasskeyAuthenticationPath(r.URL.Path) && !s.hasControlAuthorization(r) {
			http.Error(w, "admin authorization required", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isSnapshotHandoffReceiptPath(path string) bool {
	if !strings.HasPrefix(path, "/api/volumes/") {
		return false
	}
	parts := strings.Split(strings.Trim(strings.TrimPrefix(path, "/api/volumes/"), "/"), "/")
	return len(parts) == 6 && parts[0] != "" && parts[1] == "snapshots" && parts[2] != "" && parts[3] == "handoffs" && parts[4] != "" && parts[5] == "receipt"
}

func isSnapshotHandoffAttestationPath(path string) bool {
	if !strings.HasPrefix(path, "/api/volumes/") {
		return false
	}
	parts := strings.Split(strings.Trim(strings.TrimPrefix(path, "/api/volumes/"), "/"), "/")
	return len(parts) == 6 && parts[0] != "" && parts[1] == "snapshots" && parts[2] != "" && parts[3] == "handoffs" && parts[4] != "" && parts[5] == "attestations"
}

func isPeerGatewayPath(path string) bool {
	return strings.HasPrefix(path, "/api/peer-gateway/")
}

func isWorkerHandoffPath(path string) bool {
	return path == "/api/worker-handoffs" || strings.HasPrefix(path, "/api/worker-handoffs/")
}

func isPasskeyAuthenticationPath(path string) bool {
	return path == "/v1/entity/security/authentication" || path == "/v1/entity/recovery"
}

func (s *Server) hasControlAuthorization(r *http.Request) bool {
	authorization := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(strings.ToLower(authorization), "bearer ") {
		return false
	}
	token := strings.TrimSpace(authorization[len("Bearer "):])
	if token == s.adminToken {
		return true
	}
	control, ok := s.routing()
	return ok && control.AuthorizeIdentitySession(token)
}

func isControlPlanePath(path string) bool {
	if path == "/api/replication/peers" {
		return true
	}
	for _, prefix := range []string{"/v1", "/api/nodes", "/api/computers", "/api/pairing/tokens", "/api/inventories", "/api/runtime", "/api/route-leases", "/api/loads", "/api/worker-handoffs", "/api/ingress", "/api/events", "/api/engines", "/api/volumes", "/api/display", "/api/disks", "/api/drives", "/api/registry"} {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	for _, prefix := range []string{"/api/pockets"} {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	for _, prefix := range []string{"/api/entity", "/api/account-links", "/api/quarantine", "/api/grants", "/api/routes", "/api/deliveries", "/api/canonical-events", "/api/audit"} {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	return strings.HasPrefix(path, "/api/nodes/") && strings.Contains(path, "/endpoints")
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"ok":       true,
		"service":  "xalletd",
		"protocol": RuntimeProtocol,
		"version":  RuntimeVersion,
		"host":     s.host,
	}, http.StatusOK)
}

func (s *Server) handleDiscovery(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/.well-known/xallet-node" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, s.discovery(), http.StatusOK)
}

func lifecycleStateForPlugin(states []PluginLifecycleState, pluginID string) PluginLifecycleState {
	for _, state := range states {
		if strings.EqualFold(state.PluginID, strings.TrimSpace(pluginID)) {
			return state
		}
	}
	return PluginLifecycleState{PluginID: pluginID, Status: PluginStatusFailed, Health: "unavailable"}
}

func (s *Server) recordPocketIntent(pocket PocketRecord) {
	control, ok := s.routing()
	if !ok {
		return
	}
	entity, err := control.GetEntity()
	if err != nil {
		return
	}
	intent := pocketIntentFromRecord(pocket)
	control.audit(entity.ID, "POCKET_INTENT_UPDATED", pocket.PocketID, map[string]any{
		"itemCount": len(intent.Items), "applicationId": intent.ApplicationID,
	})
	control.recordReplicationValue("POCKET_INTENT_UPDATED", pocket.PocketID, entity.ID, intent)
}

func (s *Server) handleSyncEvents(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/sync/events" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if r.Method == http.MethodPost {
		s.ingestSyncEvents(w, r)
		return
	}

	limit := 100
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 {
			http.Error(w, "invalid limit", http.StatusBadRequest)
			return
		}
		limit = parsed
	}
	afterID := r.URL.Query().Get("after")
	events := s.controlEvents.ListControlEvents(afterID, limit)
	waited := false
	if len(events) == 0 && r.URL.Query().Get("waitMs") != "" {
		waitMs, err := strconv.Atoi(r.URL.Query().Get("waitMs"))
		if err != nil || waitMs < 0 || waitMs > 30000 {
			http.Error(w, "invalid waitMs", http.StatusBadRequest)
			return
		}
		if waitMs > 0 {
			waited = true
			waitContext, cancel := context.WithTimeout(r.Context(), time.Duration(waitMs)*time.Millisecond)
			waitedEvents, waitErr := s.controlEvents.WaitForControlEvents(waitContext, afterID, limit)
			cancel()
			if waitErr == nil {
				events = waitedEvents
			}
		}
	}
	nextCursor := ""
	if len(events) > 0 {
		nextCursor = events[len(events)-1].ID
	}
	writeJSON(w, map[string]any{"events": events, "nextCursor": nextCursor, "waited": waited}, http.StatusOK)
}

func (s *Server) ingestSyncEvents(w http.ResponseWriter, r *http.Request) {
	var input SyncEventBatchInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "invalid sync event payload", http.StatusBadRequest)
		return
	}
	if input.SourceNodeID == "" {
		http.Error(w, "sourceNodeId is required", http.StatusBadRequest)
		return
	}
	result, err := s.controlEvents.IngestControlEvents(input)
	if err != nil {
		switch {
		case errors.Is(err, ErrNodeNotFound):
			http.Error(w, err.Error(), http.StatusNotFound)
		case errors.Is(err, ErrNodeNotTrusted):
			http.Error(w, err.Error(), http.StatusForbidden)
		case errors.Is(err, ErrInvalidControlEvent):
			http.Error(w, err.Error(), http.StatusBadRequest)
		default:
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}
	if err := s.materializeLinkContextEvents(r.Context(), result.Ingested); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, result, http.StatusCreated)
}

func (s *Server) materializeLinkContextEvents(ctx context.Context, events []ControlEvent) error {
	control, ok := s.routing()
	if !ok {
		return nil
	}
	for _, event := range events {
		if event.Kind != ControlEventLinkContextAvailable {
			continue
		}
		if err := control.ObserveLocalLinkContext(event); err != nil {
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if _, refreshErr := s.PublishLocalRuntimeInventory(ctx); refreshErr != nil {
				return refreshErr
			}
			if retryErr := control.ObserveLocalLinkContext(event); retryErr != nil {
				return retryErr
			}
		}
		s.supervisor.WakeReconciler()
	}
	return nil
}

func (s *Server) pocketViewWithRuntime(pocketID string) (PocketView, bool) {
	view, ok := s.store.GetPocketView(pocketID)
	if !ok {
		return PocketView{}, false
	}
	control := s.store.ControlPlane()
	if control == nil {
		return view, true
	}
	for index := range view.Items {
		if view.Items[index].Uses.Link == nil && len(view.Items[index].Uses.Builders) == 0 {
			continue
		}
		runtime, err := control.ItemUseRuntime(pocketID, view.Items[index].ID)
		if err == nil {
			view.Items[index].Runtime = runtime
		}
	}
	return view, true
}

func writeJSON(w http.ResponseWriter, payload any, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); allowedCORSOrigin(origin) {
			if origin != "" {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Vary", "Origin")
			}
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func allowedCORSOrigin(origin string) bool {
	origin = strings.TrimSpace(origin)
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return false
	}
	scheme := strings.ToLower(parsed.Scheme)
	host := strings.ToLower(parsed.Hostname())
	switch scheme {
	case "http":
		return parsed.Port() != "" && (host == "localhost" || host == "127.0.0.1" || host == "::1")
	case "tauri":
		return host == "localhost" && parsed.Port() == ""
	default:
		// Link clients hosted by an extension runtime use an extension-origin
		// scheme. The kernel authorizes the transport shape, not a catalog of
		// client brands; the Link Package remains responsible for its client.
		return strings.HasSuffix(scheme, "-extension") && parsed.Port() == ""
	}
}

func validateNodeInput(input NodeRecordInput) error {
	if input.EntityID == "" {
		return httpError("entityId is required")
	}
	if input.NodeKind != "" && input.NodeKind != NodeKindHost && input.NodeKind != NodeKindGuest {
		return httpError("nodeKind must be host or guest")
	}
	if input.PeerRole != "" && input.PeerRole != PeerRoleMain && input.PeerRole != PeerRoleSync && input.PeerRole != PeerRoleLink {
		return httpError("peerRole must be main, sync, or link")
	}
	if input.PeerRole == PeerRoleMain && input.ParentNodeID != "" {
		return httpError("a main peer cannot have a parentNodeId")
	}
	if input.NodeKind == NodeKindHost && input.PeerRole != "" && input.PeerRole != PeerRoleMain {
		return httpError("a host node must have a main peer")
	}
	if input.NodeKind == NodeKindGuest && input.PeerRole != "" && input.PeerRole != PeerRoleSync {
		return httpError("a guest node must have a sync peer")
	}
	if input.PeerRole == "" {
		return httpError("peerRole is required")
	}
	switch input.Placement {
	case NodePlacementDevice, NodePlacementRemote:
	default:
		return httpError("placement must be device or remote")
	}
	if input.Platform == "" {
		return httpError("platform is required")
	}
	switch input.TrustLevel {
	case "", NodeTrustUntrusted, NodeTrustPaired, NodeTrustTrusted:
	default:
		return httpError("trustLevel must be untrusted, paired, or trusted")
	}
	return nil
}

func validatePairingTokenInput(input PairingTokenInput) error {
	if input.EntityID == "" {
		return httpError("entityId is required")
	}
	for _, role := range input.AllowedPeerRoles {
		switch role {
		case PeerRoleMain, PeerRoleLink, PeerRoleSync:
		default:
			return httpError("allowedPeerRoles must contain only main, sync, or link")
		}
	}
	if input.TTLSeconds < 0 {
		return httpError("ttlSeconds must be positive")
	}
	if input.Purpose != "" || input.ParentNodeID != "" || input.GuestComputerID != "" {
		return httpError("guest enrollment metadata is managed through the guest Computer enrollment API")
	}
	return nil
}

func (s *Server) discovery() NodeDiscovery {
	return NodeDiscovery{
		Service:    "xalletd",
		Host:       s.host,
		Version:    "0.1",
		NodeKinds:  []NodeKind{NodeKindHost, NodeKindGuest},
		PeerRoles:  []PeerRole{PeerRoleMain, PeerRoleSync, PeerRoleLink},
		Placements: []NodePlacement{NodePlacementDevice, NodePlacementRemote},
		Capabilities: []string{
			"core.runtime",
			"load.supervision",
			"load.remoteControl",
			"load.replication",
			"load.failover",
			"entity.ingress",
			peerGatewayCapability,
			"local.secrets",
			"approval.authority",
			"route.execution",
			"entity.replication",
			"account.binding",
			"link.context",
			"link.outbox",
			"mobile.shareSheet",
			"approval.prompt",
			"sync.storeForward",
			"sync.presenceWatch",
			"sync.deliveryRetry",
		},
		Endpoints: map[string]string{
			"discovery":      "/api/discovery",
			"identity":       "/api/identity",
			"pockets":        "/api/pockets",
			"pairingToken":   "/api/pairing/tokens",
			"pairingClaim":   "/api/pairing/claim",
			"nodes":          "/api/nodes",
			"computers":      "/api/computers",
			"inventories":    "/api/inventories",
			"localInventory": "/api/inventories/local",
			"syncEvents":     "/api/sync/events",
			"replication":    "/api/replication/events",
			"loads":          "/api/loads",
			"workerHandoff":  "/api/worker-handoffs",
			"ingress":        "/api/ingress",
			"peerGateway":    "/api/peer-gateway/{routeLeaseId}/{path}",
		},
	}
}

type httpError string

func (e httpError) Error() string {
	return string(e)
}
