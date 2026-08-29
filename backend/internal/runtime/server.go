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

	"github.com/akive/xallet/backend/internal/display"
	packagekernel "github.com/akive/xallet/backend/kernel"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/google/uuid"
)

type Server struct {
	host                      HostKind
	catalog                   Catalog
	store                     *Store
	controlEvents             packagekernel.ControlEventStore
	supervisor                *Supervisor
	engines                   *EngineRegistry
	planner                   PocketPlanner
	containerEngines          *ContainerEngineRegistry
	pocketController          *PocketController
	controlAdvertiseURL       string
	ingressCounter            uint64
	ingressTransport          http.RoundTripper
	adminToken                string
	requireAdmin              bool
	passkeyRPID               string
	passkeyOrigins            []string
	surfaceRuntime            *DisplaySurfaceRuntime
	surfaceMu                 sync.Mutex
	surfaces                  map[string]*DisplaySurfaceHandle
	surfaceAccess             map[string]display.AccessGrantReferences
	displayArtifactDir        string
	artifactMu                sync.Mutex
	displayArtifacts          map[string]displayArtifactRecord
	viewerMu                  sync.Mutex
	displayViewers            map[string]display.ViewerSession
	displayViewerCredentials  map[string]displayViewerCredential
	displayWebRTCProvider     WebRTCSignalingProvider
	signalingMu               sync.Mutex
	signalingQueues           map[string][]display.WebRTCSignalingMessage
	displayRateMu             sync.Mutex
	displayRate               map[string]displayRateWindow
	recordingMu               sync.Mutex
	displayRecordings         map[string]displayRecordingRecord
	displayProviderHTTPClient *http.Client
	displayProviderWait       func(context.Context, string) error
	interfacePlugins          []InterfacePlugin
	composition               RuntimeComposition
	activePluginEntries       []PluginManifest
	compositionMu             sync.RWMutex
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
	}
	surfaceRuntime := NewDisplaySurfaceRuntime(store, supervisor)
	if supervisor != nil {
		surfaceRuntime.SetNativeDisplayAdapter(supervisor.NativeDisplayAdapter())
	}
	server := &Server{
		host:                     host,
		catalog:                  catalog,
		store:                    store,
		controlEvents:            store,
		supervisor:               supervisor,
		engines:                  supervisor.engines,
		containerEngines:         supervisor.containerEngines,
		pocketController:         supervisor.pocketController,
		ingressTransport:         http.DefaultTransport,
		surfaceRuntime:           surfaceRuntime,
		surfaces:                 map[string]*DisplaySurfaceHandle{},
		surfaceAccess:            map[string]display.AccessGrantReferences{},
		displayArtifactDir:       filepath.Join(os.TempDir(), "xallet-artifacts"),
		displayArtifacts:         map[string]displayArtifactRecord{},
		displayViewers:           map[string]display.ViewerSession{},
		displayViewerCredentials: map[string]displayViewerCredential{},
		signalingQueues:          map[string][]display.WebRTCSignalingMessage{},
		displayRate:              map[string]displayRateWindow{},
		displayRecordings:        map[string]displayRecordingRecord{},
		interfacePlugins:         []InterfacePlugin{NewLegacyAPIPlugin(), NewV1InterfacePlugin(), NewRegistryInterfacePlugin(), NewControlPlaneInterfacePlugin(), NewRuntimeInterfacePlugin(), NewStorageInterfacePlugin(), NewDisplayInterfacePlugin(), NewLinkInterfacePlugin()},
		activePluginEntries:      catalog.PluginEntries(),
		passkeyRPID:              "localhost",
		passkeyOrigins:           []string{"http://localhost:8090"},
	}
	return server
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
	active, err := s.catalog.PluginEntriesForComposition(composition)
	if err != nil {
		return RuntimeComposition{}, nil, err
	}
	if err := s.supervisor.ApplyPluginComposition(ctx, active); err != nil {
		return RuntimeComposition{}, nil, err
	}
	accepted, err := s.store.SetDesiredRuntimeComposition(composition, mutation.ExpectedRevision)
	if err != nil {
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
// must be called before Routes. An empty selection is valid for an embedded
// host that supplies its own interface.
func (s *Server) SetInterfacePlugins(plugins ...InterfacePlugin) {
	s.interfacePlugins = append([]InterfacePlugin(nil), plugins...)
}

// InterfacePlugins returns the descriptors of the selected public interfaces.
func (s *Server) InterfacePlugins() []InterfacePluginDescriptor {
	descriptors := make([]InterfacePluginDescriptor, 0, len(s.interfacePlugins))
	for _, plugin := range s.interfacePlugins {
		if plugin != nil {
			descriptors = append(descriptors, plugin.Descriptor())
		}
	}
	return descriptors
}

func (s *Server) Routes() http.Handler {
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
			mux.Handle(route.Pattern, route.Handler)
		}
	}
	return withCORS(s.withControlAuth(mux))
}

func (s *Server) withControlAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Remote load commands are authenticated by their signed payload and
		// placement revision in handleRemoteLoadCommand. They must remain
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
	parts := strings.Split(strings.Trim(strings.TrimPrefix(path, "/api/volumes/"), "/"), "/")
	return len(parts) == 6 && parts[0] != "" && parts[1] == "snapshots" && parts[2] != "" && parts[3] == "handoffs" && parts[4] != "" && parts[5] == "receipt"
}

func isSnapshotHandoffAttestationPath(path string) bool {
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
	if r.URL.Path != "/api/discovery" && r.URL.Path != "/.well-known/xallet-node" {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodPost {
		s.handleRemoteLoadCommand(w, r)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, s.discovery(), http.StatusOK)
}

func (s *Server) handleIdentity(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/identity" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	identity, err := s.store.LocalIdentity()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, identity, http.StatusOK)
}

func (s *Server) handleHosts(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"active": s.host,
		"hosts":  s.catalog.Hosts(s.host),
	}, http.StatusOK)
}

func (s *Server) handleCatalog(w http.ResponseWriter, r *http.Request) {
	host := HostKind(r.URL.Query().Get("host"))
	if host == "" {
		writeJSON(w, s.catalog.List(), http.StatusOK)
		return
	}
	writeJSON(w, s.catalog.ForHost(host), http.StatusOK)
}

func (s *Server) handleRegistryServices(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/registry/services" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, RegistryBundle{
		Schema:   "xallet.registry.bundle.v1",
		Source:   s.catalog.RegistrySource(),
		Services: s.catalog.RegistryEntries(),
	}, http.StatusOK)
}

func (s *Server) handleRegistryPlugins(w http.ResponseWriter, r *http.Request) {
	const prefix = "/api/registry/plugins"
	if r.URL.Path != prefix && !strings.HasPrefix(r.URL.Path, prefix+"/") {
		http.NotFound(w, r)
		return
	}
	if r.URL.Path == prefix {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, map[string]any{
			"schema":    "xallet.plugin.registry.v1",
			"source":    s.catalog.RegistrySource(),
			"plugins":   s.catalog.PluginEntries(),
			"lifecycle": s.supervisor.PluginLifecycleStates(),
		}, http.StatusOK)
		return
	}
	suffix := strings.Trim(strings.TrimPrefix(r.URL.Path, prefix+"/"), "/")
	parts := strings.Split(suffix, "/")
	if len(parts) < 2 {
		http.NotFound(w, r)
		return
	}
	operation := parts[len(parts)-1]
	pluginID := strings.Join(parts[:len(parts)-1], "/")
	if r.Method == http.MethodGet && operation == "status" {
		state, err := s.supervisor.CheckPluginHealth(r.Context(), pluginID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		writeJSON(w, state, http.StatusOK)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var (
		state PluginLifecycleState
		err   error
	)
	switch operation {
	case "start":
		err = s.supervisor.StartPlugin(r.Context(), pluginID)
	case "stop":
		err = s.supervisor.StopPlugin(r.Context(), pluginID)
	case "restart":
		err = s.supervisor.RestartPlugin(r.Context(), pluginID)
	case "health":
		state, err = s.supervisor.CheckPluginHealth(r.Context(), pluginID)
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		state = lifecycleStateForPlugin(s.supervisor.PluginLifecycleStates(), pluginID)
		writeJSON(w, map[string]any{"error": "plugin lifecycle operation failed", "lifecycle": state}, http.StatusServiceUnavailable)
		return
	}
	if state.PluginID == "" {
		state = lifecycleStateForPlugin(s.supervisor.PluginLifecycleStates(), pluginID)
	}
	writeJSON(w, state, http.StatusOK)
}

func lifecycleStateForPlugin(states []PluginLifecycleState, pluginID string) PluginLifecycleState {
	for _, state := range states {
		if strings.EqualFold(state.PluginID, strings.TrimSpace(pluginID)) {
			return state
		}
	}
	return PluginLifecycleState{PluginID: pluginID, Status: PluginStatusFailed, Health: "unavailable"}
}

func (s *Server) handleRegistryComposition(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/registry/composition" {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodPut {
		var mutation RuntimeCompositionMutation
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&mutation); err != nil {
			http.Error(w, "invalid composition request: "+err.Error(), http.StatusBadRequest)
			return
		}
		mutation.Composition.Configured = true
		if err := validateRuntimeComposition(mutation.Composition); err != nil || strings.TrimSpace(mutation.Composition.ID) == "" {
			if err == nil {
				err = errors.New("runtime composition id is required")
			}
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		control := s.store.ControlPlane()
		if control == nil {
			http.Error(w, "xallet control plane is unavailable", http.StatusServiceUnavailable)
			return
		}
		op, err := control.CreateOperation("composition.apply", "composition:"+mutation.Composition.ID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		_, _ = control.UpdateOperation(op.ID, OperationRunning, "applying Package composition", nil)
		accepted, active, applyErr := s.ApplyRuntimeComposition(r.Context(), mutation)
		if applyErr != nil {
			_, _ = control.UpdateOperation(op.ID, OperationFailed, applyErr.Error(), nil)
			status := http.StatusUnprocessableEntity
			if errors.Is(applyErr, ErrRuntimeCompositionConflict) {
				status = http.StatusConflict
			}
			http.Error(w, applyErr.Error(), status)
			return
		}
		result := map[string]any{"composition": accepted, "activePackages": active}
		completed, _ := control.UpdateOperation(op.ID, OperationCompleted, "Package composition applied", result)
		if entity, entityErr := control.GetEntity(); entityErr == nil {
			control.audit(entity.ID, "RUNTIME_COMPOSITION_UPDATED", "composition:"+accepted.ID, map[string]any{"revision": accepted.Revision})
		}
		writeJSON(w, map[string]any{"operation": completed, "composition": accepted, "activePackages": active}, http.StatusOK)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.compositionMu.RLock()
	composition := cloneRuntimeComposition(s.composition)
	active := make([]PluginManifest, len(s.activePluginEntries))
	copy(active, s.activePluginEntries)
	s.compositionMu.RUnlock()
	writeJSON(w, map[string]any{
		"schema":         "xallet.runtime.composition.v1",
		"composition":    composition,
		"activePackages": active,
	}, http.StatusOK)
}

func (s *Server) handleRegistryObservationGrants(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/registry/observation-grants" {
		http.NotFound(w, r)
		return
	}
	control := s.store.ControlPlane()
	if control == nil {
		http.Error(w, "xallet control plane is unavailable", http.StatusServiceUnavailable)
		return
	}
	if r.Method == http.MethodGet {
		grants, err := control.ListObservationGrants()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, grants, http.StatusOK)
		return
	}
	if r.Method != http.MethodPut {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var input ObservationGrantInput
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		http.Error(w, "invalid observation grant request: "+err.Error(), http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(input.PackageID) == "" {
		http.Error(w, "packageId is required", http.StatusBadRequest)
		return
	}
	op, err := control.CreateOperation("observation.grant", "package:"+strings.TrimSpace(input.PackageID))
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	_, _ = control.UpdateOperation(op.ID, OperationRunning, "updating Package observation grant", nil)
	grant, err := control.UpsertObservationGrant(input)
	if err != nil {
		_, _ = control.UpdateOperation(op.ID, OperationFailed, err.Error(), nil)
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.supervisor.WakeReconciler()
	completed, _ := control.UpdateOperation(op.ID, OperationCompleted, "Package observation grant updated", map[string]any{"grant": grant})
	writeJSON(w, map[string]any{"operation": completed, "grant": grant}, http.StatusOK)
}

func (s *Server) handleRetiredApplicationAPI(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"error":       "the application API has been retired",
		"replacement": "/api/pockets",
	}, http.StatusGone)
}

// handleLoads is the canonical load collection and remote-command endpoint.
func (s *Server) handleLoads(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/loads" {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodPost {
		s.handleRemoteLoadCommand(w, r)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	loads := make([]Load, 0)
	for _, pocket := range s.store.ListPocketViews("") {
		loads = append(loads, pocket.Loads...)
	}
	writeJSON(w, loads, http.StatusOK)
}

func (s *Server) handleLoad(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/loads/"), "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}
	if parts[0] == "by-service-id" && len(parts) == 2 && r.Method == http.MethodGet {
		load, ok := s.store.GetRuntimeManifestByServiceID(parts[1])
		if !ok {
			http.Error(w, "load not found", http.StatusNotFound)
			return
		}
		state, _ := s.store.Get(load.ID)
		w.Header().Set("Content-Location", "/api/loads/"+load.ID)
		pocketID, item, _ := s.store.loadPocketContext(load.ID)
		writeJSON(w, newLoadView(pocketID, item, load, state), http.StatusOK)
		return
	}
	if len(parts) < 2 {
		if _, err := uuid.Parse(parts[0]); err != nil {
			http.Error(w, "load id must be a UUID", http.StatusBadRequest)
			return
		}
		if r.Method == http.MethodGet {
			load, ok := s.store.GetRuntimeManifest(parts[0])
			if !ok {
				http.Error(w, "load not found", http.StatusNotFound)
				return
			}
			state, _ := s.store.Get(load.ID)
			w.Header().Set("Content-Location", "/api/loads/"+load.ID)
			pocketID, item, _ := s.store.loadPocketContext(load.ID)
			writeJSON(w, newLoadView(pocketID, item, load, state), http.StatusOK)
			return
		}
		http.NotFound(w, r)
		return
	}
	if len(parts) >= 2 && (parts[1] == "grants" || parts[1] == "approvals") {
		s.handleScopedAuthorization(w, r, "load", parts[0], parts[1:])
		return
	}
	if _, err := uuid.Parse(parts[0]); err != nil {
		http.Error(w, "load id must be a UUID", http.StatusBadRequest)
		return
	}
	load, ok := s.store.GetRuntimeManifest(parts[0])
	if !ok {
		http.Error(w, "load not found", http.StatusNotFound)
		return
	}
	if len(parts) == 3 && parts[1] == "placement" && parts[2] == "dispatch" {
		s.handleLoadPlacementDispatch(w, r, load)
		return
	}
	if len(parts) == 3 && parts[1] == "placement" && parts[2] == "move" {
		s.handleLoadPlacementMove(w, r, load)
		return
	}
	if len(parts) == 3 && parts[1] == "placement" && parts[2] == "candidates" {
		s.handleLoadPlacementCandidates(w, r, load)
		return
	}
	if len(parts) == 3 && parts[1] == "placement" && parts[2] == "logs" {
		s.handleLoadPlacementLogs(w, r, load)
		return
	}
	if len(parts) == 3 && parts[1] == "placement" && parts[2] == "failover" {
		s.handleLoadFailover(w, r, load)
		return
	}
	if len(parts) == 2 && parts[1] == "exec" {
		s.handleLoadExec(w, r, load)
		return
	}
	if len(parts) == 2 && parts[1] == "handoff" {
		s.handleWorkerLoadHandoff(w, r, load)
		return
	}
	if len(parts) == 3 && parts[1] == "vm-snapshots" {
		s.handleVMSnapshotRestore(w, r, load, parts[2])
		return
	}
	switch parts[1] {
	case "status":
		s.handleStatus(w, r, load)
	case "logs":
		if r.Method == http.MethodPost && r.URL.Query().Get("source") == "remote" {
			s.handleRemoteLoadLogs(w, r)
		} else if r.Method == http.MethodPost {
			s.handleLoadPlacementLogs(w, r, load)
		} else {
			s.handleLogs(w, r, load)
		}
	case "desired":
		if r.Method == http.MethodPut {
			s.handleDesired(w, r, load)
		} else {
			s.handleLoadPlacementDispatch(w, r, load)
		}
	case "start", "stop", "restart":
		s.handleAction(w, r, load, parts[1])
	case "placement":
		s.handleLoadPlacement(w, r, load)
	case "observations":
		s.handleLoadObservations(w, r, load)
	case "replicas":
		s.handleLoadReplicas(w, r, load)
	case "vm-snapshots":
		s.handleVMSnapshots(w, r, load)
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) handlePockets(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/pockets" {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodPost {
		var input PocketInput
		if !decodePocketInput(w, r, &input) {
			return
		}
		pocket, err := s.store.UpsertPocket(input)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.recordPocketIntent(pocket)
		s.supervisor.WakeReconciler()
		view, _ := s.pocketViewWithRuntime(pocket.PocketID)
		writeJSON(w, view, http.StatusCreated)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	serviceID := strings.TrimSpace(r.URL.Query().Get("serviceId"))
	writeJSON(w, s.store.ListPocketViews(serviceID), http.StatusOK)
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

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/events" {
		http.NotFound(w, r)
		return
	}

	switch r.Method {
	case http.MethodGet:
		limit := 100
		if raw := r.URL.Query().Get("limit"); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil || parsed < 0 {
				http.Error(w, "invalid limit", http.StatusBadRequest)
				return
			}
			limit = parsed
		}
		writeJSON(w, map[string]any{"events": s.store.ListEvents(limit)}, http.StatusOK)
	case http.MethodPost:
		s.ingestEvent(w, r, "")
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleAdapter(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/adapters/"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] != "events" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.ingestEvent(w, r, parts[0])
}

func (s *Server) ingestEvent(w http.ResponseWriter, r *http.Request, adapterID string) {
	var input ChannelEventInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "invalid event payload", http.StatusBadRequest)
		return
	}
	if adapterID != "" {
		input.AdapterID = adapterID
	}
	if input.AdapterID == "" {
		http.Error(w, "adapterId is required", http.StatusBadRequest)
		return
	}
	if input.Provider == "" {
		http.Error(w, "provider is required", http.StatusBadRequest)
		return
	}
	event := s.store.IngestEvent(input)
	if controlPlane := s.store.ControlPlane(); controlPlane != nil {
		if err := controlPlane.RouteEvent(event); err != nil {
			s.store.AppendLog(input.AdapterID, "route event %s: %v", event.ID, err)
		} else if resolved, ok := s.store.GetEvent(event.ID); ok {
			event = resolved
		}
	}
	writeJSON(w, event, http.StatusCreated)
}

func (s *Server) handleNodes(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/nodes" {
		http.NotFound(w, r)
		return
	}

	switch r.Method {
	case http.MethodGet:
		writeJSON(w, map[string]any{"nodes": s.store.ListNodeTopologies()}, http.StatusOK)
	case http.MethodPost:
		s.upsertNode(w, r, "")
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleComputers(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/computers" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	entries, err := control.ListComputerMonitorEntries()
	if err != nil {
		routingError(w, err)
		return
	}
	writeJSON(w, map[string]any{"computers": entries}, http.StatusOK)
}

func (s *Server) handleNode(w http.ResponseWriter, r *http.Request) {
	parts := nodePathParts(r.URL)
	if len(parts) == 2 && parts[0] != "" && parts[1] == "loads" && r.Method == http.MethodGet {
		node, found := s.store.GetNode(parts[0])
		if !found {
			http.Error(w, "node not found", http.StatusNotFound)
			return
		}
		if !isRuntimePeer(node) {
			http.Error(w, "node is not a Computer host", http.StatusUnprocessableEntity)
			return
		}
		control, ok := s.routing()
		if !ok {
			http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
			return
		}
		entity, err := control.GetEntity()
		if err != nil {
			routingError(w, err)
			return
		}
		if node.EntityID != entity.ID {
			http.Error(w, "node not found", http.StatusNotFound)
			return
		}
		values, err := control.ListComputerLoadViews(node.NodeID)
		if err != nil {
			routingError(w, err)
			return
		}
		writeJSON(w, map[string]any{"nodeId": node.NodeID, "loads": values}, http.StatusOK)
		return
	}
	if len(parts) == 5 && parts[0] != "" && parts[1] == "computer" && parts[2] == "guests" && parts[3] != "" && parts[4] == "enrollment" && r.Method == http.MethodPost {
		control, ok := s.routing()
		if !ok {
			http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
			return
		}
		identity, err := s.store.LocalIdentity()
		if err != nil || identity.NodeID != parts[0] {
			http.Error(w, "guest enrollment must be managed by the local Computer", http.StatusBadRequest)
			return
		}
		if s.controlAdvertiseURL == "" {
			http.Error(w, "guest enrollment requires a configured control advertise URL", http.StatusConflict)
			return
		}
		var input GuestEnrollmentInput
		if !decodeBody(w, r, &input) {
			return
		}
		token, err := control.CreateLocalGuestEnrollment(parts[3], input.TTLSeconds)
		if err != nil {
			routingError(w, err)
			return
		}
		writeJSON(w, GuestEnrollmentBootstrap{
			Token:           token.Token,
			EntityID:        token.EntityID,
			ParentNodeID:    token.ParentNodeID,
			GuestComputerID: token.GuestComputerID,
			ClaimURL:        s.controlAdvertiseURL + "/api/pairing/claim",
			InventoryURL:    s.controlAdvertiseURL + "/api/nodes/" + url.PathEscape(token.ParentNodeID) + "/computer/guests/" + url.PathEscape(token.GuestComputerID) + "/inventory",
			ExpiresAt:       token.ExpiresAt,
		}, http.StatusCreated)
		return
	}
	if len(parts) == 5 && parts[0] != "" && parts[1] == "computer" && parts[2] == "guests" && parts[3] != "" && parts[4] == "inventory" && r.Method == http.MethodPost {
		control, ok := s.routing()
		if !ok {
			http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
			return
		}
		identity, err := s.store.LocalIdentity()
		if err != nil || identity.NodeID != parts[0] {
			http.Error(w, "guest inventory must be submitted to its local parent Computer", http.StatusBadRequest)
			return
		}
		var input GuestInventoryAdmissionInput
		if !decodeBody(w, r, &input) {
			return
		}
		node, found := s.store.GetNode(input.SourceNodeID)
		if !found {
			http.Error(w, "guest inventory source node not found", http.StatusNotFound)
			return
		}
		if err := verifyGuestInventoryAdmission(node, parts[3], input); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := control.AcceptLocalGuestEnrollmentInventory(parts[3], input.SourceNodeID, input.Inventory); err != nil {
			routingError(w, err)
			return
		}
		s.supervisor.WakeReconciler()
		writeJSON(w, map[string]any{"accepted": true, "guestComputerId": parts[3], "nodeId": input.SourceNodeID}, http.StatusAccepted)
		return
	}
	if len(parts) == 5 && parts[0] != "" && parts[1] == "computer" && parts[2] == "guests" && parts[3] != "" && parts[4] == "bind" && r.Method == http.MethodPost {
		control, ok := s.routing()
		if !ok {
			http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
			return
		}
		identity, err := s.store.LocalIdentity()
		if err != nil || identity.NodeID != parts[0] {
			http.Error(w, "guest binding must be managed by the local Computer", http.StatusBadRequest)
			return
		}
		var input GuestComputerBindingInput
		if !decodeBody(w, r, &input) {
			return
		}
		guest, err := control.BindLocalGuestComputer(parts[3], input.HostNodeID)
		if err != nil {
			routingError(w, err)
			return
		}
		s.supervisor.WakeReconciler()
		writeJSON(w, guest, http.StatusOK)
		return
	}
	if len(parts) == 6 && parts[0] != "" && parts[1] == "computer" && parts[2] == "guests" && parts[3] != "" && parts[4] == "oci" && parts[5] != "" && r.Method == http.MethodGet {
		control, ok := s.routing()
		if !ok {
			http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
			return
		}
		identity, err := s.store.LocalIdentity()
		if err != nil || identity.NodeID != parts[0] {
			http.Error(w, "guest resolution must be requested from the local Computer", http.StatusBadRequest)
			return
		}
		resolved, err := control.ResolveGuestOCIContainerRuntime(parts[3], EngineID(parts[5]))
		if err != nil {
			routingError(w, err)
			return
		}
		writeJSON(w, resolved, http.StatusOK)
		return
	}
	if len(parts) == 2 && parts[0] != "" && parts[1] == "route-leases" && r.Method == http.MethodGet {
		node, found := s.store.GetNode(parts[0])
		if !found {
			http.Error(w, "node not found", http.StatusNotFound)
			return
		}
		control, ok := s.routing()
		if !ok {
			http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
			return
		}
		if entity, err := control.GetEntity(); err != nil {
			routingError(w, err)
			return
		} else if node.EntityID != entity.ID {
			http.Error(w, "node not found", http.StatusNotFound)
			return
		}
		s.writeRouteLeaseCollection(w, r, control, "", parts[0])
		return
	}
	if len(parts) >= 2 && parts[0] != "" && parts[1] == "endpoints" {
		s.handleNodeEndpoints(w, r, parts[0], parts)
		return
	}
	if len(parts) != 1 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}

	switch r.Method {
	case http.MethodGet:
		node, ok := s.store.GetNodeTopology(parts[0])
		if !ok {
			http.Error(w, "node not found", http.StatusNotFound)
			return
		}
		detail := NodeTopologyDetail{NodeTopology: node}
		if control, available := s.routing(); available {
			entity, err := control.GetEntity()
			if err != nil && !errors.Is(err, ErrControlPlaneNotConfigured) {
				routingError(w, err)
				return
			}
			if err == nil && node.EntityID != entity.ID {
				http.Error(w, "node not found", http.StatusNotFound)
				return
			}
			if node.NodeKind != NodeKindHost && node.NodeKind != NodeKindGuest {
				writeJSON(w, detail, http.StatusOK)
				return
			}
			inventory, err := control.GetHostRuntimeInventory(node.NodeID)
			if err == nil {
				computer := inventory.Computer
				detail.Computer = &computer
			} else if !errors.Is(err, sql.ErrNoRows) {
				routingError(w, err)
				return
			}
		}
		writeJSON(w, detail, http.StatusOK)
	case http.MethodPost:
		s.upsertNode(w, r, parts[0])
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) upsertNode(w http.ResponseWriter, r *http.Request, nodeID string) {
	var input NodeRecordInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "invalid node payload", http.StatusBadRequest)
		return
	}
	if nodeID != "" {
		input.NodeID = nodeID
	}
	if err := validateNodeInput(input); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if control := s.store.ControlPlane(); control != nil {
		if entity, err := control.GetEntity(); err == nil && entity.ID != input.EntityID {
			http.Error(w, "node entity does not match authoritative entity", http.StatusConflict)
			return
		}
	}
	node, err := s.store.UpsertNode(input)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, node, http.StatusCreated)
}

func (s *Server) handlePairingTokens(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/pairing/tokens" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var input PairingTokenInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "invalid pairing token payload", http.StatusBadRequest)
		return
	}
	if err := validatePairingTokenInput(input); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if control := s.store.ControlPlane(); control != nil {
		if entity, err := control.GetEntity(); err == nil && entity.ID != input.EntityID {
			http.Error(w, "pairing entity does not match authoritative entity", http.StatusConflict)
			return
		}
	}
	token, err := s.store.CreatePairingToken(input)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, token, http.StatusCreated)
}

func (s *Server) handlePairingClaim(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/pairing/claim" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var input PairingClaimInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "invalid pairing claim payload", http.StatusBadRequest)
		return
	}
	if input.Token == "" {
		http.Error(w, "token is required", http.StatusBadRequest)
		return
	}
	if err := validateNodeInput(input.Node); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	control := s.store.ControlPlane()
	if control != nil {
		if entity, err := control.GetEntity(); err == nil && entity.ID != input.Node.EntityID {
			http.Error(w, "pairing entity does not match authoritative entity", http.StatusConflict)
			return
		}
	}

	token, enrollment := s.store.pairingToken(input.Token)
	node, err := s.store.ClaimPairingToken(input)
	if err != nil {
		switch {
		case errors.Is(err, ErrPairingTokenNotFound):
			http.Error(w, err.Error(), http.StatusNotFound)
		case errors.Is(err, ErrPairingTokenUsed):
			http.Error(w, err.Error(), http.StatusConflict)
		case errors.Is(err, ErrPairingTokenExpired),
			errors.Is(err, ErrPairingRoleNotAllowed),
			errors.Is(err, ErrPairingEntityMismatch),
			errors.Is(err, ErrPairingSignatureInvalid):
			http.Error(w, err.Error(), http.StatusBadRequest)
		default:
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}
	guestComputerID := ""
	if enrollment && token.Purpose == guestEnrollmentPurpose {
		token.PairedNodeID = node.NodeID
		if control == nil {
			http.Error(w, "guest enrollment requires routing", http.StatusServiceUnavailable)
			return
		}
		guest, err := control.AdmitLocalGuestEnrollment(token, node)
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		s.supervisor.ClearVirtualMachineGuestEnrollment(guest.VirtualizerLoadID)
		node, _ = s.store.GetNode(node.NodeID)
		guestComputerID = token.GuestComputerID
		s.supervisor.WakeReconciler()
	}
	writeJSON(w, PairingClaimResult{
		Node:            node,
		Discovery:       s.discovery(),
		SyncCursor:      node.SyncCursor,
		GuestComputerID: guestComputerID,
	}, http.StatusCreated)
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

func (s *Server) handleVMSnapshots(w http.ResponseWriter, r *http.Request, load Manifest) {
	switch r.Method {
	case http.MethodGet:
		names, err := s.supervisor.VMSnapshotList(r.Context(), load)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, map[string]any{"loadId": load.ID, "snapshots": names}, http.StatusOK)
	case http.MethodPost:
		var input struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			http.Error(w, "invalid snapshot payload", http.StatusBadRequest)
			return
		}
		if err := s.supervisor.VMCreateSnapshot(r.Context(), load, input.Name); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, map[string]any{"snapshot": input.Name}, http.StatusCreated)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleVMSnapshotRestore(w http.ResponseWriter, r *http.Request, load Manifest, name string) {
	if r.Method != http.MethodPost && r.Method != http.MethodPut {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := s.supervisor.VMRestoreSnapshot(r.Context(), load, name); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, map[string]any{"restored": name}, http.StatusOK)
}

func (s *Server) handlePocket(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/pockets/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}
	if _, err := uuid.Parse(parts[0]); err != nil {
		http.Error(w, "pocket id must be a UUID", http.StatusBadRequest)
		return
	}
	if len(parts) >= 2 && (parts[1] == "grants" || parts[1] == "approvals") {
		s.handleScopedAuthorization(w, r, "pocket", parts[0], parts[1:])
		return
	}
	if len(parts) == 2 && parts[1] == "route-leases" && r.Method == http.MethodGet {
		if _, ok := s.store.GetPocketView(parts[0]); !ok {
			http.Error(w, "pocket not found", http.StatusNotFound)
			return
		}
		control, ok := s.routing()
		if !ok {
			http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
			return
		}
		s.writeRouteLeaseCollection(w, r, control, parts[0], "")
		return
	}
	if len(parts) == 1 && r.Method == http.MethodPut {
		var input PocketInput
		if !decodePocketInput(w, r, &input) {
			return
		}
		if input.ID != "" && input.ID != parts[0] {
			http.Error(w, "Pocket metadata.id must match the pocket URL", http.StatusBadRequest)
			return
		}
		input.ID = parts[0]
		pocket, err := s.store.UpsertPocket(input)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.recordPocketIntent(pocket)
		s.supervisor.WakeReconciler()
		view, _ := s.store.GetPocketView(pocket.PocketID)
		writeJSON(w, view, http.StatusOK)
		return
	}
	if len(parts) >= 4 && parts[1] == "items" && parts[3] == "organizer" {
		s.handlePocketItemOrganizer(w, r, parts[0], parts[2], parts[4:])
		return
	}
	if len(parts) >= 4 && parts[1] == "items" && parts[3] == "actions" {
		s.handlePocketItemActions(w, r, parts[0], parts[2], parts[4:])
		return
	}
	if len(parts) == 3 && parts[1] == "items" && r.Method == http.MethodGet {
		s.handlePocketItem(w, r, parts[0], parts[2])
		return
	}
	load, hasLoad := s.store.GetRuntimeManifest(parts[0])
	if len(parts) == 1 && r.Method == http.MethodGet {
		view, ok := s.pocketViewWithRuntime(parts[0])
		if !ok {
			http.Error(w, "pocket not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Location", "/api/pockets/"+parts[0])
		writeJSON(w, view, http.StatusOK)
		return
	}
	if len(parts) == 2 && parts[1] == "loads" && r.Method == http.MethodGet {
		view, ok := s.store.GetPocketView(parts[0])
		if !ok {
			http.Error(w, "pocket not found", http.StatusNotFound)
			return
		}
		writeJSON(w, view.Loads, http.StatusOK)
		return
	}
	if len(parts) == 2 && parts[1] == "items" && r.Method == http.MethodGet {
		views, err := s.pocketController.ItemHealthForPocket(r.Context(), parts[0])
		if errors.Is(err, ErrPocketNotFound) {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]any{"pocketId": parts[0], "items": views}, http.StatusOK)
		return
	}
	if !hasLoad {
		view, ok := s.store.GetPocketView(parts[0])
		if !ok {
			http.Error(w, "pocket not found", http.StatusNotFound)
			return
		}
		if view.ApplicationID == "" {
			http.Error(w, "pocket load actions require a legacy singleton load", http.StatusConflict)
			return
		}
		s.handleApplicationPocket(w, r, view, parts[1:])
		return
	}
	if len(parts) == 2 && parts[1] == "status" {
		s.handleStatus(w, r, load)
		return
	}
	if len(parts) == 2 && parts[1] == "logs" {
		s.handleLogs(w, r, load)
		return
	}
	if len(parts) == 2 && parts[1] == "desired" {
		s.handleDesired(w, r, load)
		return
	}
	if len(parts) == 2 && (parts[1] == "start" || parts[1] == "stop" || parts[1] == "restart") {
		s.handleAction(w, r, load, parts[1])
		return
	}
	http.NotFound(w, r)
}

type pocketItemActionInput struct {
	Action     string                    `json:"action"`
	Use        string                    `json:"use,omitempty"`
	Target     LinkBindingSelectionInput `json:"target,omitempty"`
	Capability string                    `json:"capability,omitempty"`
	Payload    any                       `json:"payload,omitempty"`
}

func (s *Server) handlePocketItem(w http.ResponseWriter, _ *http.Request, pocketID, itemID string) {
	view, ok := s.pocketViewWithRuntime(pocketID)
	if !ok {
		http.Error(w, "pocket not found", http.StatusNotFound)
		return
	}
	for _, item := range view.Items {
		if item.ID == itemID {
			writeJSON(w, map[string]any{"pocketId": pocketID, "item": item}, http.StatusOK)
			return
		}
	}
	http.Error(w, "pocket Item not found", http.StatusNotFound)
}

// handlePocketItemActions is the public interaction surface for every typed
// Item use. Link is a provider-neutral context surface; the selected Package
// owns its command vocabulary.
func (s *Server) handlePocketItemActions(w http.ResponseWriter, r *http.Request, pocketID, itemID string, parts []string) {
	if len(parts) != 0 || r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	control := s.store.ControlPlane()
	if control == nil {
		http.Error(w, "item use resolution unavailable", http.StatusServiceUnavailable)
		return
	}
	var input pocketItemActionInput
	if !decodeBody(w, r, &input) {
		return
	}
	if input.Use != "link" {
		http.Error(w, "unsupported Item use", http.StatusBadRequest)
		return
	}
	var err error
	switch input.Action {
	case "select-use":
		_, err = control.SelectLinkBinding(pocketID, itemID, input.Target)
	case "approve-use":
		_, err = control.DecideLinkBinding(pocketID, itemID, true)
	case "reject-use":
		_, err = control.DecideLinkBinding(pocketID, itemID, false)
	case "release-use":
		err = control.ReleaseLinkBinding(pocketID, itemID)
	case "invoke":
		_, err = control.QueueLinkCommand(pocketID, itemID, input.Capability, input.Payload)
	default:
		http.Error(w, "unsupported Item action", http.StatusBadRequest)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.supervisor.WakeReconciler()
	view, _ := s.pocketViewWithRuntime(pocketID)
	for _, item := range view.Items {
		if item.ID == itemID {
			writeJSON(w, map[string]any{"pocketId": pocketID, "item": item}, http.StatusOK)
			return
		}
	}
	http.Error(w, "pocket Item not found", http.StatusNotFound)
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

func (s *Server) handleLinkCommandPoll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	control, ok := s.routing()
	if !ok {
		http.Error(w, "Link command interface unavailable", http.StatusServiceUnavailable)
		return
	}
	var input LinkCommandPollInput
	if !decodeBody(w, r, &input) {
		return
	}
	commands, err := control.PollLinkCommands(input)
	if err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	writeJSON(w, map[string]any{"commands": commands}, http.StatusOK)
}

func (s *Server) handleLinkCommandResult(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	control, ok := s.routing()
	if !ok {
		http.Error(w, "Link command interface unavailable", http.StatusServiceUnavailable)
		return
	}
	var input LinkCommandResultInput
	if !decodeBody(w, r, &input) {
		return
	}
	if err := control.CompleteLinkCommand(input); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	writeJSON(w, map[string]bool{"ok": true}, http.StatusOK)
}

func (s *Server) handlePocketItemOrganizer(w http.ResponseWriter, r *http.Request, pocketID, itemID string, parts []string) {
	view, ok := s.store.GetPocketView(pocketID)
	if !ok {
		http.Error(w, "pocket not found", http.StatusNotFound)
		return
	}
	var organizer PocketItem
	for _, item := range view.Items {
		if item.ID == itemID && item.Kind == PocketItemOrganizer {
			organizer = item
			break
		}
	}
	if organizer.ID == "" {
		http.Error(w, "organizer Item not found", http.StatusNotFound)
		return
	}
	if len(parts) == 0 {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, map[string]any{"pocketId": pocketID, "itemId": itemID, "item": organizer, "state": organizer.OrganizerState}, http.StatusOK)
		return
	}
	if len(parts) != 1 || r.Method != http.MethodPost || (parts[0] != "approve" && parts[0] != "reject") {
		http.NotFound(w, r)
		return
	}
	approvalID := ""
	if organizer.OrganizerState != nil {
		approvalID = organizer.OrganizerState.ApprovalID
	}
	value, err := s.store.DecidePocketItemOrganizerApproval(pocketID, itemID, approvalID, parts[0] == "approve")
	if errors.Is(err, ErrPocketNotFound) {
		http.Error(w, "pocket not found", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	s.supervisor.WakeReconciler()
	updated, _ := s.store.GetPocketView(value.PocketID)
	writeJSON(w, updated, http.StatusAccepted)
}

func (s *Server) handleApplicationPocket(w http.ResponseWriter, r *http.Request, view PocketView, action []string) {
	if len(action) != 1 {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
	defer cancel()

	switch action[0] {
	case "status":
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, view, http.StatusOK)
	case "desired":
		if r.Method != http.MethodPut {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var input struct {
			Status PocketStatus `json:"status"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			http.Error(w, "invalid desired-state payload", http.StatusBadRequest)
			return
		}
		_, err := s.store.SetPocketDesired(view.ApplicationID, input.Status)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.supervisor.WakeReconciler()
		updated, _ := s.store.GetPocketView(view.PocketID)
		writeJSON(w, updated, http.StatusAccepted)
	case "start", "stop", "restart":
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var err error
		switch action[0] {
		case "start":
			_, err = s.store.SetPocketDesired(view.ApplicationID, PocketRunning)
			if err == nil {
				err = s.supervisor.ReconcilePocket(ctx, view.PocketID)
			}
		case "stop":
			_, err = s.store.SetPocketDesired(view.ApplicationID, PocketStopped)
			if err == nil {
				err = s.supervisor.ReconcilePocket(ctx, view.PocketID)
			}
		case "restart":
			_, err = s.store.SetPocketDesired(view.ApplicationID, PocketStopped)
			if err == nil {
				err = s.supervisor.ReconcilePocket(ctx, view.PocketID)
			}
			if err == nil {
				_, err = s.store.SetPocketDesired(view.ApplicationID, PocketRunning)
			}
			if err == nil {
				err = s.supervisor.ReconcilePocket(ctx, view.PocketID)
			}
		}
		if err != nil {
			writeJSON(w, map[string]any{"pocket": view, "error": err.Error()}, http.StatusBadGateway)
			return
		}
		updated, _ := s.store.GetPocketView(view.PocketID)
		writeJSON(w, updated, http.StatusOK)
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) handleDesired(w http.ResponseWriter, r *http.Request, load Manifest) {
	if r.Method != http.MethodPut {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var input struct {
		Status LoadStatus `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "invalid desired-state payload", http.StatusBadRequest)
		return
	}
	state, err := s.supervisor.SetDesired(load, input.Status)
	if err != nil {
		writeJSON(w, map[string]any{"state": state, "error": err.Error()}, http.StatusBadRequest)
		return
	}
	writeJSON(w, state, http.StatusAccepted)
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request, load Manifest) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	state, _ := s.store.Get(load.ID)
	writeJSON(w, state, http.StatusOK)
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request, load Manifest) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	state, _ := s.store.Get(load.ID)
	logs := append([]string(nil), state.Logs...)
	if driver, err := s.supervisor.driverFor(load); err == nil && driver.Kind == DriverOCI {
		if output, err := s.supervisor.ociLogs(r.Context(), load.ID, 200); err == nil && strings.TrimSpace(output) != "" {
			logs = append(logs, output)
		}
	}
	writeJSON(w, map[string]any{"loadId": load.ID, "logs": logs}, http.StatusOK)
}

func (s *Server) handleAction(w http.ResponseWriter, r *http.Request, load Manifest, action string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
	defer cancel()

	var (
		state State
		err   error
	)
	switch action {
	case "start":
		state, err = s.supervisor.Start(ctx, load)
	case "stop":
		state, err = s.supervisor.Stop(ctx, load)
	case "restart":
		state, err = s.supervisor.Restart(ctx, load)
	}
	if err != nil {
		writeJSON(w, map[string]any{"state": state, "error": err.Error()}, http.StatusBadGateway)
		return
	}
	writeJSON(w, state, http.StatusOK)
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
