package runtime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	goruntime "runtime"
	"sort"
	"strings"
	"sync"
	"time"

	packagekernel "github.com/xallet/xallet/kernel"
	packageprotocol "github.com/xallet/xallet/protocol"
	builderprotocol "github.com/xallet/xallet/protocol/builder"
	peerroute "github.com/xallet/xallet/protocol/peerroute"
	"github.com/xallet/xallet/protocol/plugin"
	secretdelivery "github.com/xallet/xallet/protocol/secretdelivery"
)

// PluginRegistry holds separately installed Xallet plugins. It is deliberately
// independent from the generic command-driver registry. Provider plugins can
// serve virtualizer, container, package, manager, network, and storage intents;
// a package itself is an artifact managed by a manager, not a plugin kind.
type PluginRegistry struct {
	mu      sync.RWMutex
	plugins map[string]Plugin
}

func NewPluginRegistry() *PluginRegistry {
	return &PluginRegistry{plugins: make(map[string]Plugin)}
}

func (r *PluginRegistry) Register(plugin Plugin) {
	if r == nil || plugin == nil || strings.TrimSpace(plugin.ID()) == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.plugins == nil {
		r.plugins = make(map[string]Plugin)
	}
	id := strings.ToLower(strings.TrimSpace(plugin.ID()))
	versionedID := id + "@" + strings.TrimSpace(plugin.Descriptor().Version)
	if existing, ok := r.plugins[id]; !ok || comparePluginVersions(plugin.Descriptor().Version, existing.Descriptor().Version) > 0 {
		r.plugins[id] = plugin
	}
	r.plugins[versionedID] = plugin
}

func (r *PluginRegistry) RegisterAlias(alias string, plugin Plugin) {
	if r == nil || plugin == nil || strings.TrimSpace(alias) == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.plugins == nil {
		r.plugins = make(map[string]Plugin)
	}
	r.plugins[strings.ToLower(strings.TrimSpace(alias))] = plugin
}

func (r *PluginRegistry) Get(id string) (Plugin, bool) {
	if r == nil {
		return nil, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	plugin, ok := r.plugins[strings.ToLower(strings.TrimSpace(id))]
	return plugin, ok
}

// Remove unregisters one Package and all aliases that point at it. Existing
// Worker and Load records are intentionally outside this registry and remain
// available for reconciliation when the Package is selected again.
func (r *PluginRegistry) Remove(id string) (Plugin, bool) {
	if r == nil {
		return nil, false
	}
	id = strings.ToLower(strings.TrimSpace(id))
	if id == "" {
		return nil, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	plugin, ok := r.plugins[id]
	if !ok {
		return nil, false
	}
	for key, candidate := range r.plugins {
		if key == id || strings.HasPrefix(key, id+"@") || (candidate != nil && strings.EqualFold(candidate.ID(), id)) {
			delete(r.plugins, key)
		}
	}
	return plugin, true
}

func (r *PluginRegistry) GetVersion(id, version string) (Plugin, bool) {
	if strings.TrimSpace(version) == "" {
		return r.Get(id)
	}
	if plugin, ok := r.Get(strings.TrimSpace(id) + "@" + strings.TrimSpace(version)); ok {
		return plugin, true
	}
	// Registry references commonly use a semver range (for example ^0.1.0),
	// while installed plugins are indexed by their concrete version. Resolve a
	// compatible latest plugin when no exact version key exists.
	plugin, ok := r.Get(id)
	if !ok || !pluginVersionSatisfies(plugin.Descriptor().Version, version) {
		return nil, false
	}
	return plugin, true
}

// List returns the canonical installed Packages in stable order. It is used
// by capability-based observation in an unconfigured development runtime; the
// caller still selects by the Package's declared role and capability rather
// than by a provider-family identifier.
func (r *PluginRegistry) List() []Plugin {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	values := make([]Plugin, 0, len(r.plugins))
	seen := make(map[string]struct{})
	for id, value := range r.plugins {
		if value == nil || strings.ToLower(strings.TrimSpace(id)) != strings.ToLower(strings.TrimSpace(value.ID())) {
			continue
		}
		canonicalID := strings.ToLower(strings.TrimSpace(value.ID()))
		if canonicalID == "" {
			continue
		}
		if _, exists := seen[canonicalID]; exists {
			continue
		}
		seen[canonicalID] = struct{}{}
		values = append(values, value)
	}
	sort.Slice(values, func(i, j int) bool { return strings.ToLower(values[i].ID()) < strings.ToLower(values[j].ID()) })
	return values
}

func (r *PluginRegistry) LifecycleStates() []PluginLifecycleState {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	states := make([]PluginLifecycleState, 0)
	seen := make(map[string]struct{})
	for id, plugin := range r.plugins {
		canonicalID := strings.ToLower(strings.TrimSpace(plugin.ID()))
		if canonicalID == "" || id != canonicalID {
			continue
		}
		if _, exists := seen[canonicalID]; exists {
			continue
		}
		seen[canonicalID] = struct{}{}
		if lifecycle, ok := plugin.(PluginLifecycle); ok {
			states = append(states, lifecycle.LifecycleState())
			continue
		}
		states = append(states, PluginLifecycleState{
			PluginID: canonicalID, Version: plugin.Descriptor().Version,
			Status: PluginStatusConfigured, Health: "unknown",
		})
	}
	sort.Slice(states, func(i, j int) bool { return states[i].PluginID < states[j].PluginID })
	return states
}

func (r *PluginRegistry) Start(ctx context.Context, id string) error {
	plugin, ok := r.Get(id)
	if !ok {
		return fmt.Errorf("plugin %s is not registered", id)
	}
	lifecycle, ok := plugin.(PluginLifecycle)
	if !ok {
		return fmt.Errorf("plugin %s does not expose lifecycle control", id)
	}
	return lifecycle.Start(ctx)
}

func (r *PluginRegistry) Stop(ctx context.Context, id string) error {
	plugin, ok := r.Get(id)
	if !ok {
		return fmt.Errorf("plugin %s is not registered", id)
	}
	lifecycle, ok := plugin.(PluginLifecycle)
	if !ok {
		return fmt.Errorf("plugin %s does not expose lifecycle control", id)
	}
	return lifecycle.Stop(ctx)
}

func (r *PluginRegistry) Restart(ctx context.Context, id string) error {
	plugin, ok := r.Get(id)
	if !ok {
		return fmt.Errorf("plugin %s is not registered", id)
	}
	lifecycle, ok := plugin.(PluginLifecycle)
	if !ok {
		return fmt.Errorf("plugin %s does not expose lifecycle control", id)
	}
	return lifecycle.Restart(ctx)
}

func (r *PluginRegistry) CheckHealth(ctx context.Context, id string) (PluginLifecycleState, error) {
	plugin, ok := r.Get(id)
	if !ok {
		return PluginLifecycleState{}, fmt.Errorf("plugin %s is not registered", id)
	}
	lifecycle, ok := plugin.(PluginLifecycle)
	if !ok {
		return PluginLifecycleState{PluginID: plugin.ID(), Version: plugin.Descriptor().Version, Status: PluginStatusConfigured, Health: "unknown"}, nil
	}
	return lifecycle.CheckHealth(ctx)
}

// StopAll terminates every lifecycle-managed Package owned by this host. The
// registry keeps the Package records intact so the kernel can still expose a
// stopped lifecycle projection after shutdown; it only releases the child
// processes and transports.
func (r *PluginRegistry) StopAll(ctx context.Context) error {
	if r == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var stopErrs []error
	for _, state := range r.LifecycleStates() {
		if err := r.Stop(ctx, state.PluginID); err != nil {
			stopErrs = append(stopErrs, fmt.Errorf("stop Package %s: %w", state.PluginID, err))
		}
	}
	return errors.Join(stopErrs...)
}

func (s *Supervisor) SetPlugin(plugin Plugin) {
	if plugin == nil {
		return
	}
	s.reconcileMu.Lock()
	if s.plugins == nil {
		s.plugins = NewPluginRegistry()
	}
	s.plugins.Register(plugin)
	s.reconcileMu.Unlock()
	// A newly installed provider can satisfy a previously blocked Core or
	// Organizer Item. Reconcile promptly instead of waiting for the periodic
	// monitor tick.
	s.WakeReconciler()
}

// Shutdown releases all process-backed Package resources owned by this
// Supervisor. xalletd calls this after its public interfaces stop accepting
// requests so persistent Package IPC endpoints do not outlive the daemon.
func (s *Supervisor) Shutdown(ctx context.Context) error {
	if s == nil {
		return nil
	}
	var stopErr error
	if s.peerRouteGateway != nil {
		s.peerRouteGateway.Close()
	}
	if s.plugins != nil {
		stopErr = s.plugins.StopAll(ctx)
	}
	peerRouteErr := s.StopPeerRouteFacade(ctx)
	secretErr := s.StopSecretDeliveryFacade(ctx)
	if stopErr != nil {
		return stopErr
	}
	if peerRouteErr != nil {
		return peerRouteErr
	}
	return secretErr
}

func (s *Supervisor) SetWorkerHandoffPolicy(policy packagekernel.WorkerHandoffPolicy) {
	s.workerHandoffPolicy = policy
}

func (s *Supervisor) WorkerHandoffPolicy() packagekernel.WorkerHandoffPolicy {
	return s.workerHandoffPolicy
}

// ConfigurePlugins registers executable artifacts selected by the registry.
// Downloading and verifying artifacts belongs to the registry installer; this
// method only connects installed artifacts to the runtime plugin registry.
func (s *Supervisor) ConfigurePlugins(ctx context.Context, root string, manifests []PluginManifest) error {
	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()
	return s.configurePluginsLocked(ctx, root, manifests)
}

func (s *Supervisor) configurePluginsLocked(ctx context.Context, root string, manifests []PluginManifest) error {
	return s.configurePluginsWithStartupPolicyLocked(ctx, root, manifests, false)
}

func (s *Supervisor) configurePluginsWithStartupPolicyLocked(ctx context.Context, root string, manifests []PluginManifest, requireReady bool) error {
	if anyPackageDeclaresRuntimeSecretDelivery(manifests) {
		if err := s.StartSecretDeliveryFacade(ctx); err != nil {
			return err
		}
	}
	if anyPackageProvidesPeerRouteGateway(manifests) {
		if err := s.StartPeerRouteFacade(ctx); err != nil {
			return err
		}
	}
	for _, manifest := range manifests {
		if err := validatePluginActivationManifest(s.ipcRoot, manifest); err != nil {
			return err
		}
		if existing, ok := s.plugins.Get(manifest.ID); ok && existing != nil && comparePluginVersions(existing.Descriptor().Version, manifest.Version) == 0 {
			if strings.TrimSpace(manifest.Provider) != "" {
				s.plugins.RegisterAlias(manifest.Provider, existing)
			}
			continue
		}
		executable, installErr := installPlugin(ctx, root, manifest)
		if installErr != nil {
			return installErr
		}
		if strings.TrimSpace(executable) == "" {
			continue
		}
		environment := map[string]string{
			"XALLET_PACKAGE_ID":      manifest.ID,
			"XALLET_PACKAGE_VERSION": manifest.Version,
		}
		if packageDeclaresRuntimeSecretDelivery(manifest) {
			if s.secretDelivery == nil {
				return fmt.Errorf("Package %s requires unavailable secret delivery", manifest.ID)
			}
			endpoint, endpointErr := packageIPCEndpoint(s.ipcRoot, secretDeliveryFacadeID)
			if endpointErr != nil {
				return endpointErr
			}
			session, sessionErr := s.secretDelivery.RegisterPackage(manifest.ID)
			if sessionErr != nil {
				return fmt.Errorf("create secret delivery session for Package %s: %w", manifest.ID, sessionErr)
			}
			environment[secretdelivery.EndpointEnvironment] = endpoint
			environment[secretdelivery.SessionEnvironment] = session
		}
		if manifestProvides(manifest, peerroute.Capability) {
			if s.peerRouteFacade == nil {
				return fmt.Errorf("Package %s requires unavailable peer-route facade", manifest.ID)
			}
			endpoint, endpointErr := packageIPCEndpoint(s.ipcRoot, peerRouteFacadeID)
			if endpointErr != nil {
				return endpointErr
			}
			session, sessionErr := s.peerRouteFacade.RegisterPackage(manifest.ID)
			if sessionErr != nil {
				return fmt.Errorf("create peer-route facade session for Package %s: %w", manifest.ID, sessionErr)
			}
			environment[peerroute.FacadeEndpointEnvironment] = endpoint
			environment[peerroute.FacadeSessionEnvironment] = session
		}
		if containsPluginKind(manifest.Kinds, pluginprotocol.KindInterface) {
			facadeEndpoint, endpointErr := packageIPCEndpoint(s.ipcRoot, "interface-facade")
			if endpointErr != nil {
				return endpointErr
			}
			environment["XALLET_INTERFACE_FACADE_ENDPOINT"] = facadeEndpoint
		}
		if driver := strings.TrimSpace(manifest.Driver); driver != "" {
			environment["XALLET_PACKAGE_DRIVER"] = driver
		}
		if len(manifest.Config) > 0 && string(manifest.Config) != "null" {
			environment["XALLET_PACKAGE_CONFIG"] = string(manifest.Config)
		}
		descriptor := pluginprotocol.Descriptor{
			ID:            manifest.ID,
			Version:       manifest.Version,
			Protocol:      manifest.Protocol,
			Roles:         packageRoleStrings(manifest.EffectiveRoles()),
			Kinds:         manifest.Kinds,
			Surfaces:      append([]pluginprotocol.Surface(nil), manifest.Surfaces...),
			Capabilities:  manifest.Capabilities,
			Provides:      manifest.Provides,
			Requires:      packageRequirementDescriptors(manifest.Requires),
			Relationships: append([]packageprotocol.PackageRelationship(nil), manifest.Relationships...),
			SecretRefs:    append([]packageprotocol.SecretReference(nil), manifest.SecretRefs...),
			Permissions:   manifest.Permissions,
			Platforms:     manifest.Platforms,
		}
		transport := strings.ToLower(strings.TrimSpace(manifest.Transport))
		var plugin *ProcessPlugin
		switch transport {
		case "", "stdio":
			plugin = NewProcessPluginWithDescriptor(manifest.ID, executable, nil, environment, root, descriptor)
		case "ipc":
			endpoint, endpointErr := packageIPCEndpoint(s.ipcRoot, manifest.ID)
			if endpointErr != nil {
				return endpointErr
			}
			plugin = NewPersistentProcessPluginWithDescriptor(manifest.ID, executable, nil, environment, root, endpoint, descriptor)
		default:
			return fmt.Errorf("Package %s uses unsupported transport %q", manifest.ID, manifest.Transport)
		}
		s.plugins.Register(plugin)
		if lifecycle, ok := interface{}(plugin).(PluginLifecycle); ok {
			// A failed Package is retained and reported in lifecycle state; one
			// unavailable provider must not prevent the kernel from starting.
			if err := lifecycle.Start(ctx); err != nil && requireReady {
				return fmt.Errorf("Package %s failed to start", manifest.ID)
			}
		}
		if strings.TrimSpace(manifest.Provider) != "" {
			s.plugins.RegisterAlias(manifest.Provider, plugin)
			s.WakeReconciler()
		}
	}
	s.packageSelectionMu.Lock()
	s.activePluginManifests = make(map[string]PluginManifest, len(manifests))
	for _, manifest := range manifests {
		s.activePluginManifests[strings.ToLower(strings.TrimSpace(manifest.ID))] = clonePluginManifest(manifest)
	}
	s.packageSelectionMu.Unlock()
	s.configureContainerManagerPackagesLocked(manifests)
	s.configurePackageManagerPackagesLocked(manifests)
	s.configureVirtualizerOrganizerPackagesLocked(manifests)
	s.configureComputerObserverPackagesLocked(manifests)
	s.configureInteractionEngineOrganizerPackagesLocked(manifests)
	s.configureDisplayOrganizerPackagesLocked(manifests)
	s.configureWebviewOrganizerPackagesLocked(manifests)
	s.configureFilesystemObserverPackagesLocked(manifests)
	s.configureFilesystemVolumeOrganizerPackagesLocked(manifests)
	s.configureDriveMountOrganizerPackagesLocked(manifests)
	s.configureNetworkObserverPackagesLocked(manifests)
	s.configureApplicationGatewayPackagesLocked(manifests)
	s.configurePeerRouteGatewayPackagesLocked(manifests)
	s.configureEventDeliveryWorkerPackagesLocked(manifests)
	s.configureShellOrganizerPackagesLocked(manifests)
	s.configureScriptWorkerPackagesLocked(manifests)
	return nil
}

func anyPackageProvidesPeerRouteGateway(manifests []PluginManifest) bool {
	for _, manifest := range manifests {
		if manifestProvides(manifest, peerroute.Capability) {
			return true
		}
	}
	return false
}

func anyPackageDeclaresRuntimeSecretDelivery(manifests []PluginManifest) bool {
	for _, manifest := range manifests {
		if packageDeclaresRuntimeSecretDelivery(manifest) {
			return true
		}
	}
	return false
}

func packageDeclaresRuntimeSecretDelivery(manifest PluginManifest) bool {
	for _, reference := range manifest.SecretRefs {
		if reference.Name == secretdelivery.ReferenceName && reference.Capability == secretdelivery.Capability {
			return true
		}
	}
	return false
}

func packageIPCEndpoint(root, packageID string) (string, error) {
	endpoint, err := packageIPCEndpointName(root, packageID, goruntime.GOOS)
	if err != nil {
		return "", err
	}
	if goruntime.GOOS != "windows" {
		// Validate the canonical state-root IPC directory even when the full
		// socket path is too long and the endpoint must use the short-path
		// fallback. A malicious or accidental symlink at the canonical location
		// must never be silently bypassed.
		if err := ensurePrivatePackageIPCDirectory(filepath.Dir(endpoint)); err != nil {
			return "", err
		}
		if len(endpoint) >= unixSocketPathLimit {
			endpoint, err = shortPackageIPCEndpoint(root, packageID)
			if err != nil {
				return "", err
			}
			if err := ensurePrivatePackageIPCDirectory(filepath.Dir(endpoint)); err != nil {
				return "", err
			}
		}
	}
	return endpoint, nil
}

func ensurePrivatePackageIPCDirectory(directory string) error {
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return fmt.Errorf("create Package IPC directory: %w", err)
	}
	info, err := os.Lstat(directory)
	if err != nil {
		return errors.New("cannot inspect Package IPC directory")
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0o077 != 0 {
		return errors.New("Package IPC directory must be a private directory without group or other access, not a symlink")
	}
	return nil
}

// macOS and several Unix implementations cap the complete sockaddr path,
// not just the socket filename. Keep the normal state-root location whenever
// it fits, but use a private, hashed temporary directory for long state roots
// such as an app-support path or a test sandbox path.
const unixSocketPathLimit = 100

func shortPackageIPCEndpoint(root, packageID string) (string, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("resolve short Package IPC root: %w", err)
	}
	digest := sha256.Sum256([]byte(strings.ToLower(absRoot) + "\x00" + strings.ToLower(strings.TrimSpace(packageID))))
	directory := filepath.Join(os.TempDir(), "xallet-ipc", fmt.Sprintf("%x", digest[:12]))
	return filepath.Join(directory, "endpoint.sock"), nil
}

func packageIPCEndpointName(root, packageID, platform string) (string, error) {
	packageID = strings.ToLower(strings.TrimSpace(packageID))
	if packageID == "" {
		return "", errors.New("Package IPC endpoint requires a Package id")
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("resolve Package IPC root: %w", err)
	}
	// A bounded digest avoids punctuation collisions and excessively long
	// socket names. Windows pipes also need the root because they are global.
	identity := packageID
	if platform == "windows" {
		identity = strings.ToLower(absRoot) + "\x00" + packageID
	}
	digest := sha256.Sum256([]byte(identity))
	name := fmt.Sprintf("%x", digest[:16])
	if platform == "windows" {
		return `\\.\pipe\xallet-` + name, nil
	}
	endpoint := filepath.Join(absRoot, ".xallet", "ipc", name+".sock")
	if len([]byte(endpoint)) <= portableUnixSocketPathLimit {
		return endpoint, nil
	}
	// Darwin's sockaddr_un path is shorter than Linux's. Keep a deterministic,
	// instance-isolated fallback in a private /tmp child when the configured
	// data root cannot fit in the portable budget. packageIPCEndpoint creates
	// and validates that child as mode 0700 before any listener is opened.
	rootDigest := sha256.Sum256([]byte(absRoot))
	shortRoot := filepath.Join("/tmp", fmt.Sprintf("xallet-ipc-%x", rootDigest[:12]))
	return filepath.Join(shortRoot, name+".sock"), nil
}

const portableUnixSocketPathLimit = 100

func validatePluginActivationManifest(root string, manifest PluginManifest) error {
	packageID := strings.TrimSpace(manifest.ID)
	if packageID == "" {
		return errors.New("active Package id is required")
	}
	if strings.TrimSpace(manifest.Version) == "" {
		return errors.New("active Package version is required")
	}
	if manifest.Protocol != pluginprotocol.Version {
		return fmt.Errorf("plugin %s uses unsupported protocol %q", packageID, manifest.Protocol)
	}
	switch transport := strings.ToLower(strings.TrimSpace(manifest.Transport)); transport {
	case "", "stdio":
	case "ipc":
		if _, err := packageIPCEndpoint(root, packageID); err != nil {
			return err
		}
	default:
		return fmt.Errorf("Package %s uses unsupported transport %q", packageID, manifest.Transport)
	}
	return nil
}

func (s *Supervisor) configureContainerManagerPackagesLocked(manifests []PluginManifest) {
	s.ociManagerPackage = nil
	s.ociManagerPackageID = ""
	if s.containerEngines != nil {
		s.containerEngines.ClearPackageEngines()
		s.containerEngines.SetPackageFallback(s.allowOCIFallback.Load())
	}
	manifest, invoker, found := s.resolveConfiguredPackage(manifests, "container.lifecycle", packageprotocol.RoleManager)
	if !found {
		return
	}
	s.ociManagerPackage = invoker
	s.ociManagerPackageID = manifest.ID
	if s.containerEngines == nil {
		return
	}
	for _, engineID := range []EngineID{EngineDocker, EnginePodman, EngineAppleContainer} {
		if engine := newPackageContainerEngine(invoker, manifest.ID, engineID, s.secretDelivery); engine != nil {
			s.containerEngines.SetPackageEngine(engine)
		}
	}
}

func manifestProvides(manifest PluginManifest, wanted string) bool {
	for _, provided := range manifest.Provides {
		if strings.EqualFold(strings.TrimSpace(provided), wanted) {
			return true
		}
	}
	return false
}

func (s *Supervisor) configurePackageManagerPackagesLocked(manifests []PluginManifest) {
	if s.packageAdapterExplicit {
		return
	}
	defaultAdapter := PackageAdapter(UnavailablePackageAdapter{})
	manifest, invoker, found := s.resolveConfiguredPackage(manifests, "package.install.action", packageprotocol.RoleManager)
	if found {
		if adapter := newPackageInstallerAdapter(invoker, manifest.ID); adapter != nil {
			defaultAdapter = adapter
		}
	}
	routes := map[string]PackageAdapter{}
	for _, manager := range configuredPackageManagerRouteKeys(manifests) {
		manifest, invoker, found := s.resolveConfiguredPackage(manifests, packageManagerInstallCapability(manager), packageprotocol.RoleManager)
		if !found {
			continue
		}
		if adapter := newScopedPackageInstallerAdapter(invoker, manifest.ID, manager); adapter != nil {
			routes[manager] = adapter
		}
	}
	if len(routes) == 0 {
		s.packageAdapter = defaultAdapter
		return
	}
	s.packageAdapter = &packageManagerRouter{fallback: defaultAdapter, routes: routes}
}

func (s *Supervisor) configureVirtualizerOrganizerPackagesLocked(manifests []PluginManifest) {
	s.virtualizerPackage = nil
	s.virtualizerPackageID = ""
	s.virtualizerDiskPackage = nil
	s.vmPackageManagers = make(map[VMHypervisor]VirtualMachineManager)
	manifest, invoker, found := s.resolveConfiguredPackage(manifests, "virtualizer.lifecycle", packageprotocol.RoleOrganizer)
	if found {
		if adapter := newPackageVirtualizerAdapter(invoker, manifest.ID); adapter != nil {
			s.virtualizerPackage = adapter
			s.virtualizerPackageID = manifest.ID
			if diskAdapter, ok := adapter.(VirtualizerDiskAdapter); ok {
				s.virtualizerDiskPackage = diskAdapter
			}
			if machineProvider, ok := adapter.(VirtualizerMachineProvider); ok {
				for _, hypervisor := range []VMHypervisor{HypervisorQEMU, HypervisorVirtualization} {
					if manager, available := machineProvider.MachineManager(hypervisor); available {
						s.vmPackageManagers[hypervisor] = manager
					}
				}
			}
		}
	}
}

func (s *Supervisor) configureComputerObserverPackagesLocked(manifests []PluginManifest) {
	s.computerPackageMu.Lock()
	defer s.computerPackageMu.Unlock()
	s.computerPackage = nil
	s.computerPackageID = ""
	manifest, invoker, found := s.resolveConfiguredPackage(manifests, "computer.environment", packageprotocol.RoleOrganizer)
	if found {
		s.computerPackage = invoker
		s.computerPackageID = manifest.ID
	}
}

func (s *Supervisor) configureInteractionEngineOrganizerPackagesLocked(manifests []PluginManifest) {
	s.interactionEnginePackage = nil
	s.interactionEnginePackageID = ""
	manifest, invoker, found := s.resolveConfiguredPackage(manifests, "interaction.engine.provider", packageprotocol.RoleOrganizer)
	if found {
		s.interactionEnginePackage = invoker
		s.interactionEnginePackageID = manifest.ID
	}
}

func (s *Supervisor) configureDisplayOrganizerPackagesLocked(manifests []PluginManifest) {
	s.displayPackage = nil
	manifest, invoker, found := s.resolveConfiguredPackage(manifests, "display.surface.native", packageprotocol.RoleOrganizer)
	if found {
		nodeID := ""
		if s.store != nil {
			if identity, err := s.store.LocalIdentity(); err == nil {
				nodeID = identity.NodeID
			}
		}
		if adapter := newPackageNativeDisplayAdapter(invoker, manifest.ID, nodeID, s); adapter != nil {
			s.displayPackage = adapter
		}
	}
}

func (s *Supervisor) configureWebviewOrganizerPackagesLocked(manifests []PluginManifest) {
	s.webviewPackage = nil
	_, invoker, found := s.resolveConfiguredPackage(manifests, "webview.cdp", packageprotocol.RoleOrganizer)
	if !found {
		_, invoker, found = s.resolveConfiguredPackage(manifests, "webview.scene", packageprotocol.RoleOrganizer)
	}
	if found {
		s.webviewPackage = invoker
	}
}

func (s *Supervisor) configureFilesystemObserverPackagesLocked(manifests []PluginManifest) {
	s.filesystemPackage = nil
	s.filesystemPackageID = ""
	manifest, invoker, found := s.resolveConfiguredPackage(manifests, "filesystem.usage", packageprotocol.RoleOrganizer)
	if found {
		s.filesystemPackage = invoker
		s.filesystemPackageID = manifest.ID
	}
}

func (s *Supervisor) configureFilesystemVolumeOrganizerPackagesLocked(manifests []PluginManifest) {
	s.filesystemVolumePackage = nil
	s.filesystemVolumePackageID = ""
	manifest, invoker, found := s.resolveConfiguredPackage(manifests, "filesystem.volume", packageprotocol.RoleOrganizer)
	if found {
		nodeID := ""
		if s.store != nil {
			if identity, err := s.store.LocalIdentity(); err == nil {
				nodeID = identity.NodeID
			}
		}
		if adapter := newPackageFilesystemVolumeAdapter(invoker, manifest.ID, nodeID, s); adapter != nil {
			s.filesystemVolumePackage = adapter
			s.filesystemVolumePackageID = manifest.ID
		}
	}
	s.applyFilesystemVolumeProviderLocked()
}

func (s *Supervisor) applyFilesystemVolumeProviderLocked() {
	if s == nil || s.pocketController == nil {
		return
	}
	if s.filesystemVolumePackage != nil {
		s.pocketController.SetLocalXSI(s.filesystemVolumePackage)
		return
	}
	if s.allowFilesystemVolumeFallback.Load() {
		s.pocketController.SetLocalXSI(LocalXSI{})
		return
	}
	s.pocketController.SetLocalXSI(unavailableLocalXSI{})
}

func (s *Supervisor) configureDriveMountOrganizerPackagesLocked(manifests []PluginManifest) {
	s.driveMountPackage = nil
	manifest, invoker, found := s.resolveConfiguredPackage(manifests, "storage.mount", packageprotocol.RoleOrganizer)
	if found {
		s.driveMountPackage = newPackageDriveMountAdapter(invoker, manifest.ID)
	}
}

func (s *Supervisor) configureNetworkObserverPackagesLocked(manifests []PluginManifest) {
	s.networkPackage = nil
	manifest, invoker, found := s.resolveConfiguredPackage(manifests, "network.probe", packageprotocol.RoleOrganizer)
	if found {
		nodeID := ""
		if s.store != nil {
			if identity, err := s.store.LocalIdentity(); err == nil {
				nodeID = identity.NodeID
			}
		}
		if adapter := newPackageNetworkProbe(invoker, manifest.ID, nodeID, s); adapter != nil {
			s.networkPackage = adapter
		}
	}
	if prober, ok := s.healthProber.(*DefaultHealthProber); ok {
		prober.SetNetworkProbeAdapter(s.networkPackage)
	}
}

// configureApplicationGatewayPackagesLocked binds only the selected ingress
// Organizer. The kernel still owns Pocket plans, route leases, approvals, and
// public URL projection; the Package owns native listeners and forwarding.
func (s *Supervisor) configureApplicationGatewayPackagesLocked(manifests []PluginManifest) {
	s.applicationGatewayPackage = nil
	s.applicationGatewayPackageID = ""
	manifest, invoker, found := s.resolveConfiguredPackage(manifests, applicationGatewayPackageCapability, packageprotocol.RoleOrganizer)
	if found {
		s.applicationGatewayPackage = invoker
		s.applicationGatewayPackageID = manifest.ID
	}
	s.applyApplicationGatewayProviderLocked()
}

// applyApplicationGatewayProviderLocked is called while reconcileMu is held.
// A direct gateway is intentionally available only before composition is made
// explicit. Once explicit, a missing selected Organizer fails closed.
func (s *Supervisor) applyApplicationGatewayProviderLocked() {
	if s == nil || s.pocketController == nil {
		return
	}
	if s.applicationGatewayPackage != nil && strings.TrimSpace(s.applicationGatewayPackageID) != "" {
		nodeID := ""
		if s.store != nil {
			if identity, err := s.store.LocalIdentity(); err == nil {
				nodeID = identity.NodeID
			}
		}
		s.pocketController.SetApplicationGateway(newPackageApplicationGateway(s.applicationGatewayPackage, s.applicationGatewayPackageID, nodeID, s))
		return
	}
	if s.allowApplicationGatewayFallback.Load() {
		s.pocketController.SetApplicationGateway(newDirectApplicationGateway(NewPocketGateway()))
		return
	}
	s.pocketController.SetApplicationGateway(unavailableApplicationGateway{})
}

// configurePeerRouteGatewayPackagesLocked selects the Organizer that owns
// local .xt listeners and forwarding. Route authority and signing remain in
// the kernel facade.
func (s *Supervisor) configurePeerRouteGatewayPackagesLocked(manifests []PluginManifest) {
	s.peerRouteGatewayPackage = nil
	s.peerRouteGatewayPackageID = ""
	manifest, invoker, found := s.resolveConfiguredPackage(manifests, peerroute.Capability, packageprotocol.RoleOrganizer)
	if found {
		s.peerRouteGatewayPackage = invoker
		s.peerRouteGatewayPackageID = manifest.ID
	}
	s.applyPeerRouteGatewayProviderLocked()
}

func (s *Supervisor) applyPeerRouteGatewayProviderLocked() {
	if s == nil {
		return
	}
	if s.peerRouteGateway != nil {
		s.peerRouteGateway.Close()
	}
	if s.peerRouteGatewayPackage != nil && strings.TrimSpace(s.peerRouteGatewayPackageID) != "" {
		nodeID := ""
		if s.store != nil {
			if identity, err := s.store.LocalIdentity(); err == nil {
				nodeID = identity.NodeID
			}
		}
		s.peerRouteGateway = newPackagePeerRouteGateway(s.peerRouteGatewayPackage, s.peerRouteGatewayPackageID, nodeID, s)
		return
	}
	if s.allowPeerRouteGatewayFallback.Load() {
		s.peerRouteGateway = NewPeerRouteGateway()
		return
	}
	s.peerRouteGateway = unavailablePeerRouteGateway{}
}

// configureEventDeliveryWorkerPackagesLocked binds the generic signed HTTP
// event-consumer Worker only after normal capability and role resolution. The
// control plane retains route selection, signing, retries, audit, and durable
// state; this Worker owns the permitted network request itself.
func (s *Supervisor) configureEventDeliveryWorkerPackagesLocked(manifests []PluginManifest) {
	s.deliveryPackageMu.Lock()
	defer s.deliveryPackageMu.Unlock()
	s.eventDeliveryPackage = nil
	s.eventDeliveryPackageID = ""
	manifest, invoker, found := s.resolveConfiguredPackage(manifests, "event.delivery.http", packageprotocol.RoleWorker)
	if !found {
		return
	}
	s.eventDeliveryPackage = invoker
	s.eventDeliveryPackageID = manifest.ID
}

func (s *Supervisor) configureShellOrganizerPackagesLocked(manifests []PluginManifest) {
	s.shellPackage = nil
	manifest, invoker, found := s.resolveConfiguredPackage(manifests, "shell.probe", packageprotocol.RoleOrganizer)
	if found {
		if adapter := newPackageShellProbe(invoker, manifest.ID); adapter != nil {
			s.shellPackage = adapter
		}
	}
	if prober, ok := s.healthProber.(*DefaultHealthProber); ok {
		prober.SetShellProbeAdapter(s.shellPackage)
	}
}

func (s *Supervisor) configureScriptWorkerPackagesLocked(manifests []PluginManifest) {
	s.scriptPackage = nil
	_, invoker, found := s.resolveConfiguredPackage(manifests, "worker.local-script", packageprotocol.RoleWorker)
	if found {
		s.scriptPackage = invoker
	}
}

// resolveConfiguredPackage is the activation boundary for standalone
// Packages. Composition order is not provider authority: the kernel resolves
// the requested capability against the declared role and the Package's public
// descriptor, then the Supervisor binds only the selected invoker.
func (s *Supervisor) resolveConfiguredPackage(manifests []PluginManifest, capability string, role packageprotocol.Role) (PluginManifest, PluginInvoker, bool) {
	if s == nil || s.plugins == nil {
		return PluginManifest{}, nil, false
	}
	capability = strings.TrimSpace(capability)
	if capability == "" {
		return PluginManifest{}, nil, false
	}
	candidates := make([]packagekernel.ResolutionCandidate, 0, len(manifests))
	invokers := make(map[string]PluginInvoker)
	selectedManifests := make(map[string]PluginManifest)
	for _, manifest := range manifests {
		if !manifestProvides(manifest, capability) {
			continue
		}
		if !packageRolePresent(manifest.EffectiveRoles(), packageRoleFromProtocol(role)) {
			continue
		}
		provider, found := s.plugins.Get(manifest.ID)
		invoker, ok := provider.(PluginInvoker)
		if !found || !ok {
			continue
		}
		packageID := strings.TrimSpace(manifest.ID)
		if packageID == "" {
			continue
		}
		provided := append([]string(nil), manifest.Provides...)
		provided = append(provided, capability)
		roles := packageProtocolRoles(manifest.EffectiveRoles())
		if len(roles) == 0 {
			roles = []packageprotocol.Role{role}
		}
		candidates = append(candidates, packagekernel.ResolutionCandidate{
			PackageID: packageID, PackageRoles: roles,
			Capabilities: uniqueSortedStrings(provided), Status: "available", Health: "healthy", Trust: string(manifest.EffectiveTrust()),
		})
		invokers[packageID] = invoker
		selectedManifests[packageID] = clonePluginManifest(manifest)
	}
	trail, err := packagekernel.ResolveCapability(packagekernel.CapabilityResolutionRequest{
		ID: "composition:" + capability, Capability: capability,
	}, candidates)
	if err != nil || trail.Status != packagekernel.ResolutionResolved {
		return PluginManifest{}, nil, false
	}
	invoker, found := invokers[trail.SelectedPackageID]
	manifest, manifestFound := selectedManifests[trail.SelectedPackageID]
	if !found || !manifestFound {
		return PluginManifest{}, nil, false
	}
	return manifest, invoker, true
}

// resolveExecutionPlugin binds a provider implementation for an execution
// path. During an explicit composition, the registry is only an implementation
// store: the active manifest set is the authority for whether a Package may be
// invoked. Unconfigured development runtimes retain direct ID/provider lookup
// for injected adapters and local development.
func (s *Supervisor) resolveExecutionPlugin(id, provider, version string, role PackageRole) (Plugin, bool) {
	if s == nil || s.plugins == nil {
		return nil, false
	}
	s.packageSelectionMu.RLock()
	defer s.packageSelectionMu.RUnlock()
	return s.resolveExecutionPluginSnapshot(id, provider, version, role)
}

func (s *Supervisor) resolveExecutionPluginSnapshot(id, provider, version string, role PackageRole) (Plugin, bool) {
	if s == nil || s.plugins == nil {
		return nil, false
	}
	id = strings.TrimSpace(id)
	provider = strings.TrimSpace(provider)

	if !s.compositionConfigured {
		lookup := id
		if lookup == "" {
			lookup = provider
		}
		return s.plugins.GetVersion(lookup, version)
	}
	for _, manifest := range s.activePluginManifests {
		if role != "" && !packageRolePresent(manifest.EffectiveRoles(), role) {
			continue
		}
		matchesID := id != "" && strings.EqualFold(strings.TrimSpace(manifest.ID), id)
		matchesProvider := id == "" && provider != "" && strings.EqualFold(strings.TrimSpace(manifest.Provider), provider)
		if !matchesID && !matchesProvider {
			continue
		}
		selectedVersion := firstNonEmpty(version, manifest.Version)
		return s.plugins.GetVersion(manifest.ID, selectedVersion)
	}
	return nil, false
}

func packageRoleFromProtocol(role packageprotocol.Role) PackageRole {
	switch role {
	case packageprotocol.RoleOrganizer:
		return PackageRoleOrganizer
	case packageprotocol.RoleManager:
		return PackageRoleManager
	case packageprotocol.RoleBuilder:
		return PackageRoleBuilder
	case packageprotocol.RoleWorker:
		return PackageRoleWorker
	default:
		return PackageRole("")
	}
}

// resolveObservedPackage applies the same capability/role selection to
// observation Packages. A non-empty active Package set is enough during
// startup; compositionConfigured covers an explicit kernel-only composition,
// where a removed Package must not be rediscovered by its legacy ID.
func (s *Supervisor) resolveObservedPackage(capability string, role packageprotocol.Role, developmentID string) (PluginManifest, PluginInvoker, bool) {
	if s == nil || s.plugins == nil {
		return PluginManifest{}, nil, false
	}
	s.packageSelectionMu.RLock()
	manifests := pluginManifestMapValues(s.activePluginManifests)
	configured := s.compositionConfigured
	s.packageSelectionMu.RUnlock()
	if configured || len(manifests) > 0 {
		return s.resolveConfiguredPackage(manifests, capability, role)
	}
	if strings.TrimSpace(developmentID) == "" {
		for _, provider := range s.plugins.List() {
			descriptor := provider.Descriptor()
			if !packageRolePresent(packageRolesFromStrings(descriptor.Roles), packageRoleFromProtocol(role)) || !containsStringFold(descriptor.Provides, capability) {
				continue
			}
			invoker, ok := provider.(PluginInvoker)
			if !ok {
				continue
			}
			return PluginManifest{ID: invoker.ID(), Driver: "", Provides: append([]string(nil), descriptor.Provides...)}, invoker, true
		}
		return PluginManifest{}, nil, false
	}
	provider, found := s.plugins.Get(developmentID)
	if !found || provider == nil {
		return PluginManifest{}, nil, false
	}
	invoker, ok := provider.(PluginInvoker)
	if !ok {
		return PluginManifest{}, nil, false
	}
	return PluginManifest{ID: invoker.ID()}, invoker, true
}

// NativeDisplayAdapter returns the selected display Organizer action boundary.
// It is nil when the active composition does not provide native display
// actions; the caller decides whether a development fallback is permitted.
func (s *Supervisor) NativeDisplayAdapter() NativeDisplayAdapter {
	if s == nil {
		return nil
	}
	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()
	return s.displayPackage
}

// ActivePluginManifests returns the last resolved Package set applied to this
// Supervisor. It is a desired composition view, not a replacement for the
// complete registry catalog.
func (s *Supervisor) ActivePluginManifests() []PluginManifest {
	if s == nil {
		return nil
	}
	s.packageSelectionMu.RLock()
	defer s.packageSelectionMu.RUnlock()
	return pluginManifestMapValues(s.activePluginManifests)
}

// ApplyPluginComposition changes the active Package set without deleting
// Worker or Load records. Workers using removed or replaced Packages are
// stopped first; removed Packages quarantine their desired Workers, while a
// replacement can resume the same Worker identity on the next reconciliation.
func (s *Supervisor) ApplyPluginComposition(ctx context.Context, manifests []PluginManifest) error {
	return s.applyPluginComposition(ctx, manifests, nil)
}

// accept persists the chosen revision after readiness but before committing
// Worker policy changes. Its failure uses the same process recovery boundary.
func (s *Supervisor) applyPluginComposition(ctx context.Context, manifests []PluginManifest, accept func() error) (resultErr error) {
	if s == nil || s.plugins == nil {
		return fmt.Errorf("plugin registry is unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateInterfaceSelection(manifests); err != nil {
		return err
	}
	next := make(map[string]PluginManifest, len(manifests))
	for _, manifest := range manifests {
		if err := validatePluginActivationManifest(s.ipcRoot, manifest); err != nil {
			return err
		}
		key := strings.ToLower(strings.TrimSpace(manifest.ID))
		if _, exists := next[key]; exists {
			return fmt.Errorf("active Package %s is selected more than once", manifest.ID)
		}
		next[key] = clonePluginManifest(manifest)
	}
	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	s.packageSelectionMu.RLock()
	previous := make(map[string]PluginManifest, len(s.activePluginManifests))
	for id, manifest := range s.activePluginManifests {
		previous[id] = clonePluginManifest(manifest)
	}
	s.packageSelectionMu.RUnlock()
	// Resolve/download every new artifact before stopping the currently active
	// set. A registry failure therefore leaves the old composition serving.
	for _, manifest := range manifests {
		prior, tracked := previous[strings.ToLower(strings.TrimSpace(manifest.ID))]
		if existing, ok := s.plugins.Get(manifest.ID); ok && existing != nil && comparePluginVersions(existing.Descriptor().Version, manifest.Version) == 0 && (!tracked || samePluginActivation(prior, manifest)) {
			continue
		}
		executable, err := installPlugin(ctx, s.root, manifest)
		if err != nil {
			return err
		}
		if tracked && !samePluginActivation(prior, manifest) && executable == "" {
			return fmt.Errorf("replacement artifact unavailable for Package %s", manifest.ID)
		}
	}

	if err := ctx.Err(); err != nil {
		return err
	}
	originals := make(map[string]Plugin)
	wasReady := make(map[string]bool)
	touched := make(map[string]bool)
	for id := range previous {
		if original, found := s.plugins.Get(id); found {
			originals[id] = original
			if lifecycle, ok := original.(PluginLifecycle); ok {
				wasReady[id] = lifecycle.LifecycleState().Ready
			}
		}
	}
	defer func() {
		if resultErr != nil {
			recoveryCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
			defer cancel()
			resultErr = errors.Join(resultErr, s.restorePluginCompositionLocked(recoveryCtx, previous, originals, wasReady, touched))
		}
	}()
	for _, previousManifest := range pluginManifestMapValues(previous) {
		id := strings.ToLower(strings.TrimSpace(previousManifest.ID))
		nextManifest, stillSelected := next[id]
		changed := stillSelected && !samePluginActivation(previousManifest, nextManifest)
		if stillSelected && !changed {
			continue
		}
		touched[id] = true
		if err := s.stopWorkersForPackageLocked(ctx, previousManifest.ID); err != nil {
			return err
		}
		if previousPlugin, found := s.plugins.Get(previousManifest.ID); found {
			if lifecycle, ok := previousPlugin.(PluginLifecycle); ok {
				if err := lifecycle.Stop(ctx); err != nil {
					return fmt.Errorf("stop Package %s: %w", previousManifest.ID, err)
				}
			}
			s.plugins.Remove(previousManifest.ID)
		}
	}

	for id := range next {
		if _, tracked := previous[id]; !tracked {
			// Preserve a caller-supplied Package already registered outside the
			// selected manifest set; configure does not replace it at this version.
			if existing, found := s.plugins.Get(id); found {
				originals[id] = existing
				if comparePluginVersions(existing.Descriptor().Version, next[id].Version) != 0 {
					touched[id] = true
					if lifecycle, ok := existing.(PluginLifecycle); ok {
						wasReady[id] = lifecycle.LifecycleState().Ready
					}
				}
			} else {
				touched[id] = true
			}
		}
	}
	if err := s.configurePluginsWithStartupPolicyLocked(ctx, s.root, manifests, true); err != nil {
		return err
	}
	// Cancellation before the persistence boundary must recover the previous
	// selection, even when an empty set or a provider ignores its context.
	if err := ctx.Err(); err != nil {
		return err
	}
	if accept != nil {
		if err := accept(); err != nil {
			return err
		}
	}
	for id, prior := range previous {
		if _, selected := next[id]; !selected {
			s.store.QuarantinePackageWorkers(prior.ID, "Worker Package was removed from the active composition")
		} else if touched[id] {
			s.store.ResumePackageWorkers(prior.ID)
		}
	}
	// configurePluginsLocked records the full set; retain an explicit copy here
	// so a composition with no executable artifact still has durable intent.
	s.packageSelectionMu.Lock()
	s.activePluginManifests = next
	s.compositionConfigured = true
	s.packageSelectionMu.Unlock()
	for id, manifest := range next {
		if _, previousSelected := previous[id]; !previousSelected {
			s.store.ResumePackageWorkers(manifest.ID)
		}
	}
	s.WakeReconciler()
	return nil
}

// Compare declarative content, ignoring JSON object order and whitespace while
// retaining exact numbers and ordered arrays (such as command arguments).
func samePluginActivation(a, b PluginManifest) bool {
	normalize := func(manifest PluginManifest) (any, error) {
		payload, err := json.Marshal(manifest)
		if err != nil {
			return nil, err
		}
		decoder := json.NewDecoder(bytes.NewReader(payload))
		decoder.UseNumber()
		var value any
		err = decoder.Decode(&value)
		return value, err
	}
	left, leftErr := normalize(a)
	right, rightErr := normalize(b)
	return leftErr == nil && rightErr == nil && reflect.DeepEqual(left, right)
}

func (s *Supervisor) stopWorkersForPackageLocked(ctx context.Context, packageID string) error {
	for _, load := range s.store.ListRuntimeManifestsForPackage(packageID) {
		state, ok := s.store.Get(load.ID)
		if !ok || (state.Status != StatusRunning && state.Status != StatusStarting) {
			continue
		}
		driver, err := s.driverFor(load)
		if err != nil || driver == nil || strings.TrimSpace(driver.Package) != strings.TrimSpace(packageID) {
			continue
		}
		if _, err := s.stopWorkerPackage(ctx, load, driver); err != nil {
			return fmt.Errorf("stop Worker %s before changing Package %s: %w", load.WorkerID, packageID, err)
		}
	}
	return nil
}

func clonePluginManifest(manifest PluginManifest) PluginManifest {
	manifest.Roles = append([]PackageRole(nil), manifest.Roles...)
	manifest.Kinds = append([]pluginprotocol.Kind(nil), manifest.Kinds...)
	manifest.Surfaces = append([]pluginprotocol.Surface(nil), manifest.Surfaces...)
	manifest.Capabilities = append([]string(nil), manifest.Capabilities...)
	manifest.Provides = append([]string(nil), manifest.Provides...)
	manifest.Requires = append([]PackageRequirement(nil), manifest.Requires...)
	manifest.Conflicts = append([]PackageRequirement(nil), manifest.Conflicts...)
	manifest.Relationships = append([]packageprotocol.PackageRelationship(nil), manifest.Relationships...)
	manifest.SecretRefs = append([]packageprotocol.SecretReference(nil), manifest.SecretRefs...)
	manifest.Platforms = append([]string(nil), manifest.Platforms...)
	manifest.Config = append(json.RawMessage(nil), manifest.Config...)
	manifest.Artifacts = append([]PluginArtifact(nil), manifest.Artifacts...)
	manifest.Permissions = append([]string(nil), manifest.Permissions...)
	if manifest.Signature != nil {
		signature := *manifest.Signature
		manifest.Signature = &signature
	}
	return manifest
}

func pluginManifestMapValues(values map[string]PluginManifest) []PluginManifest {
	result := make([]PluginManifest, 0, len(values))
	for _, manifest := range values {
		result = append(result, clonePluginManifest(manifest))
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}

func packageRoleStrings(roles []PackageRole) []string {
	values := make([]string, 0, len(roles))
	for _, role := range roles {
		values = append(values, string(role))
	}
	return values
}

func packageRolesFromStrings(values []string) []PackageRole {
	return observedPackageRoles(values)
}

func containsStringFold(values []string, wanted string) bool {
	for _, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), strings.TrimSpace(wanted)) {
			return true
		}
	}
	return false
}

func packageRequirementDescriptors(requirements []PackageRequirement) []pluginprotocol.Requirement {
	values := make([]pluginprotocol.Requirement, 0, len(requirements))
	for _, requirement := range requirements {
		values = append(values, pluginprotocol.Requirement{
			PackageID: requirement.PackageID, Version: requirement.Version,
			Capability: requirement.Capability, Role: string(requirement.Role),
		})
	}
	return values
}

// SetVirtualizerComponent is retained as a source-compatible name while the
// first plugin category migrates from virtualizer adapters to plugins.
func (s *Supervisor) SetVirtualizerComponent(component VirtualizerComponent) {
	s.SetPlugin(component)
}

func (s *Supervisor) PluginLifecycleStates() []PluginLifecycleState {
	if s == nil {
		return nil
	}
	states := []PluginLifecycleState{}
	if s.plugins != nil {
		states = append(states, s.plugins.LifecycleStates()...)
	}
	seen := make(map[string]struct{}, len(states))
	for _, state := range states {
		seen[strings.ToLower(strings.TrimSpace(state.PluginID))] = struct{}{}
	}
	// A selected Package without a host artifact is still part of the
	// composition. Report it explicitly so a headless operator can see why a
	// capability is unavailable instead of mistaking it for an unselected
	// Package. The reason is deliberately generic and contains no host path.
	s.packageSelectionMu.RLock()
	for _, manifest := range s.activePluginManifests {
		key := strings.ToLower(strings.TrimSpace(manifest.ID))
		if key == "" {
			continue
		}
		if _, exists := seen[key]; exists {
			continue
		}
		states = append(states, PluginLifecycleState{
			PluginID: manifest.ID, Version: manifest.Version,
			Status: PluginStatusFailed, Health: "unavailable",
			LastError: "Package artifact unavailable",
		})
		seen[key] = struct{}{}
	}
	s.packageSelectionMu.RUnlock()
	sort.Slice(states, func(i, j int) bool { return states[i].PluginID < states[j].PluginID })
	return states
}

func (s *Supervisor) StartPlugin(ctx context.Context, id string) error {
	if s == nil || s.plugins == nil {
		return fmt.Errorf("plugin registry is unavailable")
	}
	packageID := strings.TrimSpace(id)
	s.reconcileMu.Lock()
	err := s.plugins.Start(ctx, packageID)
	if err == nil {
		resumed := s.store.ResumePackageWorkers(packageID)
		s.auditPackageLifecycle(packageID, "PACKAGE_STARTED", len(resumed))
	}
	s.reconcileMu.Unlock()
	if err == nil {
		s.WakeReconciler()
	}
	return err
}

func (s *Supervisor) StopPlugin(ctx context.Context, id string) error {
	if s == nil || s.plugins == nil {
		return fmt.Errorf("plugin registry is unavailable")
	}
	packageID := strings.TrimSpace(id)
	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()
	if err := s.stopWorkersForPackageLocked(ctx, packageID); err != nil {
		return err
	}
	if err := s.plugins.Stop(ctx, packageID); err != nil {
		return err
	}
	quarantined := s.store.QuarantinePackageWorkers(packageID, "Worker Package was stopped by an operator")
	s.auditPackageLifecycle(packageID, "PACKAGE_STOPPED", len(quarantined))
	return nil
}

func (s *Supervisor) RestartPlugin(ctx context.Context, id string) error {
	if s == nil || s.plugins == nil {
		return fmt.Errorf("plugin registry is unavailable")
	}
	if err := s.StopPlugin(ctx, id); err != nil {
		return err
	}
	return s.StartPlugin(ctx, id)
}

func (s *Supervisor) auditPackageLifecycle(packageID, kind string, workerCount int) {
	if s == nil || s.store == nil || s.store.ControlPlane() == nil || strings.TrimSpace(packageID) == "" {
		return
	}
	control := s.store.ControlPlane()
	entity, err := control.GetEntity()
	if err != nil || entity.ID == "" {
		return
	}
	control.audit(entity.ID, kind, packageID, map[string]any{
		"packageId": packageID, "workerCount": workerCount,
	})
}

func (s *Supervisor) CheckPluginHealth(ctx context.Context, id string) (PluginLifecycleState, error) {
	if s == nil {
		return PluginLifecycleState{}, fmt.Errorf("plugin registry is unavailable")
	}
	if s.plugins == nil {
		return PluginLifecycleState{}, fmt.Errorf("plugin registry is unavailable")
	}
	if _, found := s.plugins.Get(id); !found {
		for _, state := range s.PluginLifecycleStates() {
			if strings.EqualFold(strings.TrimSpace(state.PluginID), strings.TrimSpace(id)) {
				return state, nil
			}
		}
	}
	return s.plugins.CheckHealth(ctx, id)
}

type builderObservationPackage struct {
	manifest PluginManifest
	invoker  PluginInvoker
}

type packageObservationPackage struct {
	manifest PluginManifest
	invoker  PluginInvoker
}

// resolveBuilderObservationPackages returns every selected Builder Package
// that owns a toolchain observation scope. Unlike action capabilities, these
// observation scopes are additive: a composition may select Python, Node,
// and a generic toolchain observer together and xalletd merges their facts.
func (s *Supervisor) resolveBuilderObservationPackages() []builderObservationPackage {
	if s == nil || s.plugins == nil {
		return nil
	}
	s.packageSelectionMu.RLock()
	manifests := pluginManifestMapValues(s.activePluginManifests)
	configured := s.compositionConfigured
	s.packageSelectionMu.RUnlock()
	if !configured && len(manifests) == 0 {
		manifest, invoker, found := s.resolveObservedPackage("runtime.toolchain-observation", packageprotocol.RoleBuilder, "xallet.io/toolchain-observer")
		if !found {
			return nil
		}
		return []builderObservationPackage{{manifest: manifest, invoker: invoker}}
	}

	providers := make([]builderObservationPackage, 0, len(manifests))
	seen := make(map[string]struct{})
	for _, manifest := range manifests {
		if !packageRolePresent(manifest.EffectiveRoles(), PackageRoleBuilder) || !builderObservationManifest(manifest) {
			continue
		}
		packageID := strings.TrimSpace(manifest.ID)
		if packageID == "" {
			continue
		}
		key := strings.ToLower(packageID)
		if _, exists := seen[key]; exists {
			continue
		}
		provider, found := s.plugins.Get(packageID)
		invoker, ok := provider.(PluginInvoker)
		if !found || !ok {
			continue
		}
		seen[key] = struct{}{}
		providers = append(providers, builderObservationPackage{manifest: manifest, invoker: invoker})
	}
	sort.Slice(providers, func(i, j int) bool { return providers[i].manifest.ID < providers[j].manifest.ID })
	return providers
}

func builderObservationManifest(manifest PluginManifest) bool {
	for _, provided := range manifest.Provides {
		provided = strings.ToLower(strings.TrimSpace(provided))
		if provided == "runtime.toolchain-observation" || provided == "build.toolchain-observation" || strings.HasPrefix(provided, builderprotocol.ScopedObservationCapabilityPrefix) {
			return true
		}
	}
	return false
}

// ObserveBuilderPackages asks all selected Builder Packages for normalized
// local software facts. Each Package remains responsible for its own probe;
// xalletd only merges the normalized observations at the host boundary.
func (s *Supervisor) ObserveBuilderPackages(ctx context.Context, observedAt time.Time, candidates []builderprotocol.Candidate) ([]HostRuntimePackage, error) {
	if s == nil || s.plugins == nil {
		return nil, fmt.Errorf("builder Package registry is unavailable")
	}
	providers := s.resolveBuilderObservationPackages()
	if len(providers) == 0 {
		return nil, fmt.Errorf("toolchain observer Package is not installed")
	}
	identity, err := s.store.LocalIdentity()
	if err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	byID := make(map[string]HostRuntimePackage)
	var firstErr error
	successful := 0
	for _, provider := range providers {
		observed, observeErr := s.observeBuilderPackage(ctx, observedAt, identity.NodeID, candidates, provider)
		if observeErr != nil {
			if firstErr == nil {
				firstErr = observeErr
			}
			continue
		}
		successful++
		for _, packageValue := range observed {
			if _, exists := byID[packageValue.ID]; !exists {
				byID[packageValue.ID] = packageValue
			}
		}
	}
	if successful == 0 {
		return nil, firstErr
	}
	packages := make([]HostRuntimePackage, 0, len(byID))
	for _, packageValue := range byID {
		packages = append(packages, packageValue)
	}
	sort.Slice(packages, func(i, j int) bool { return packages[i].ID < packages[j].ID })
	return packages, nil
}

func (s *Supervisor) observeBuilderPackage(ctx context.Context, observedAt time.Time, nodeID string, candidates []builderprotocol.Candidate, provider builderObservationPackage) ([]HostRuntimePackage, error) {
	packageID := provider.manifest.ID
	request := builderprotocol.NewRequest("package-observation:"+packageID, candidates...)
	payload, err := json.Marshal(request)
	if err != nil {
		return nil, fmt.Errorf("encode builder observation request for %s: %w", packageID, err)
	}
	invocation := PluginInvocation{
		Operation: pluginprotocol.OperationObserve,
		Kind:      pluginprotocol.KindPackage,
		PackageID: packageID,
		NodeID:    nodeID,
		Load:      Manifest{ID: request.RequestID, ItemID: packageID},
		Driver:    &Driver{Component: packageID},
		Intent:    payload,
	}
	invocation, err = admitPackageInvocation(invocation, provider.invoker, packageprotocol.RoleBuilder)
	if err != nil {
		return nil, err
	}
	result, err := provider.invoker.Invoke(ctx, invocation)
	if err != nil {
		return nil, err
	}
	if result.Observation == nil {
		return nil, fmt.Errorf("Builder Package %s returned no package observation", packageID)
	}
	packages := make([]HostRuntimePackage, 0, len(result.Observation.Packages))
	for _, observed := range result.Observation.Packages {
		if strings.TrimSpace(observed.ID) == "" {
			continue
		}
		packages = append(packages, HostRuntimePackage{
			Schema: "xallet.runtime.package.v1", ID: observed.ID, Name: observed.Name,
			Roles: observedPackageRoles(observed.Roles, PackageRoleBuilder), SourceKind: firstNonEmpty(observed.SourceKind, observed.Kind),
			Version: observed.Version, Capabilities: uniqueSortedStrings(observed.Capabilities),
			Status: observed.Status, ObservedByPackageID: packageID, ObservedAt: observedAt,
		})
	}
	return packages, nil
}

// resolvePackageObservationPackages returns every selected Organizer Package
// that provides the neutral computer.packages observation surface. Provider
// families are intentionally absent from this selection path: a registry can
// add another observer without adding a kernel branch.
func (s *Supervisor) resolvePackageObservationPackages() []packageObservationPackage {
	if s == nil || s.plugins == nil {
		return nil
	}
	s.packageSelectionMu.RLock()
	manifests := pluginManifestMapValues(s.activePluginManifests)
	configured := s.compositionConfigured
	s.packageSelectionMu.RUnlock()
	providers := make([]packageObservationPackage, 0)
	seen := make(map[string]struct{})
	if configured || len(manifests) > 0 {
		for _, manifest := range manifests {
			if !manifestProvides(manifest, "computer.packages") || !packageRolePresent(manifest.EffectiveRoles(), PackageRoleOrganizer) {
				continue
			}
			provider, found := s.plugins.Get(manifest.ID)
			invoker, ok := provider.(PluginInvoker)
			if !found || !ok {
				continue
			}
			key := strings.ToLower(strings.TrimSpace(manifest.ID))
			if key == "" {
				continue
			}
			seen[key] = struct{}{}
			providers = append(providers, packageObservationPackage{manifest: manifest, invoker: invoker})
		}
	} else {
		for _, provider := range s.plugins.List() {
			descriptor := provider.Descriptor()
			if !packageRolePresent(packageRolesFromStrings(descriptor.Roles), PackageRoleOrganizer) || !containsStringFold(descriptor.Provides, "computer.packages") {
				continue
			}
			invoker, ok := provider.(PluginInvoker)
			if !ok {
				continue
			}
			key := strings.ToLower(strings.TrimSpace(invoker.ID()))
			if key == "" {
				continue
			}
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			providers = append(providers, packageObservationPackage{
				manifest: PluginManifest{ID: invoker.ID(), Version: descriptor.Version, Provides: append([]string(nil), descriptor.Provides...)},
				invoker:  invoker,
			})
		}
	}
	sort.Slice(providers, func(i, j int) bool { return providers[i].manifest.ID < providers[j].manifest.ID })
	return providers
}

// ObservePackageInventory asks selected Package Observer Organizers that
// provide the generic computer.packages observation capability for normalized
// local Package and relationship facts. The kernel does not identify a
// software family; each selected Package owns that vocabulary.
func (s *Supervisor) ObservePackageInventory(ctx context.Context, observedAt time.Time) ([]HostRuntimePackage, []HostRuntimeRelation, error) {
	if s == nil || s.plugins == nil {
		return nil, nil, fmt.Errorf("Manager Package registry is unavailable")
	}
	providers := s.resolvePackageObservationPackages()
	if len(providers) == 0 {
		return nil, nil, fmt.Errorf("computer Package observer is not installed")
	}
	identity, err := s.store.LocalIdentity()
	if err != nil {
		return nil, nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	packages := []HostRuntimePackage{}
	relations := []HostRuntimeRelation{}
	var firstErr error
	successful := 0
	for _, provider := range providers {
		packageID := provider.manifest.ID
		invocation := PluginInvocation{
			Operation: pluginprotocol.OperationObserve,
			Kind:      pluginprotocol.KindOrganizer,
			PackageID: packageID,
			NodeID:    identity.NodeID,
			Load:      Manifest{ID: "package-observation:" + packageID, ItemID: packageID},
			Driver:    &Driver{Component: firstNonEmpty(provider.manifest.Driver, "package-observer")},
		}
		invocation, invokeErr := admitPackageInvocation(invocation, provider.invoker, packageprotocol.RoleOrganizer)
		if invokeErr != nil {
			if firstErr == nil {
				firstErr = invokeErr
			}
			continue
		}
		result, invokeErr := provider.invoker.Invoke(ctx, invocation)
		if invokeErr != nil {
			if firstErr == nil {
				firstErr = invokeErr
			}
			continue
		}
		if result.Observation == nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("Package Observer %s returned no package observation", packageID)
			}
			continue
		}
		observedPackages, observedRelations := runtimePackagesFromObservation(*result.Observation, observedAt, packageID, PackageRoleOrganizer)
		packages = append(packages, observedPackages...)
		relations = append(relations, observedRelations...)
		successful++
	}
	if successful == 0 {
		if firstErr != nil {
			return nil, nil, firstErr
		}
		return nil, nil, fmt.Errorf("Package Observers returned no observations")
	}
	sort.Slice(packages, func(i, j int) bool { return packages[i].ID < packages[j].ID })
	sort.Slice(relations, func(i, j int) bool {
		if relations[i].From == relations[j].From {
			return relations[i].To < relations[j].To
		}
		return relations[i].From < relations[j].From
	})
	return packages, relations, nil
}

// ObserveInstallerManagerPackages asks the independently scoped installer
// Manager Package for normalized managers, installations, and relationships.
func (s *Supervisor) ObserveInstallerManagerPackages(ctx context.Context, observedAt time.Time) ([]HostRuntimePackage, []HostRuntimeInstallation, []HostRuntimeRelation, error) {
	if s == nil || s.plugins == nil {
		return nil, nil, nil, fmt.Errorf("installer Manager Package registry is unavailable")
	}
	manifest, invoker, ok := s.resolveObservedPackage("package.install", packageprotocol.RoleManager, "xallet.io/installer-observer")
	if !ok {
		return nil, nil, nil, fmt.Errorf("installer observer Package is not installed")
	}
	packageID := manifest.ID
	identity, err := s.store.LocalIdentity()
	if err != nil {
		return nil, nil, nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	invocation := PluginInvocation{
		Operation: pluginprotocol.OperationObserve,
		Kind:      pluginprotocol.KindManager,
		PackageID: packageID,
		NodeID:    identity.NodeID,
		Load:      Manifest{ID: "package-observation:" + packageID, ItemID: packageID},
		Driver:    &Driver{Component: "installer-observer"},
	}
	invocation, err = admitPackageInvocation(invocation, invoker, packageprotocol.RoleManager)
	if err != nil {
		return nil, nil, nil, err
	}
	result, err := invoker.Invoke(ctx, invocation)
	if err != nil {
		return nil, nil, nil, err
	}
	if result.Observation == nil {
		return nil, nil, nil, fmt.Errorf("installer observer returned no package observation")
	}
	packages := make([]HostRuntimePackage, 0, len(result.Observation.Packages))
	for _, observed := range result.Observation.Packages {
		if strings.TrimSpace(observed.ID) == "" {
			continue
		}
		packages = append(packages, HostRuntimePackage{
			Schema: "xallet.runtime.package.v1", ID: observed.ID, Name: observed.Name,
			Roles: observedPackageRoles(observed.Roles, PackageRoleManager), SourceKind: firstNonEmpty(observed.SourceKind, observed.Kind),
			Version: observed.Version, Capabilities: uniqueSortedStrings(observed.Capabilities),
			Ownership: "observed", Status: observed.Status, ObservedByPackageID: packageID, ObservedAt: observedAt,
		})
	}
	installations := make([]HostRuntimeInstallation, 0, len(result.Observation.Installations))
	for _, observed := range result.Observation.Installations {
		if strings.TrimSpace(observed.ID) == "" || strings.TrimSpace(observed.PackageID) == "" || strings.TrimSpace(observed.Name) == "" {
			continue
		}
		installations = append(installations, HostRuntimeInstallation{
			Schema: "xallet.runtime.installation.v1", ID: observed.ID, PackageID: observed.PackageID,
			Name: observed.Name, Version: observed.Version, Status: observed.Status, ObservedByPackageID: packageID, ObservedAt: observedAt,
		})
	}
	relations := make([]HostRuntimeRelation, 0, len(result.Observation.Relations))
	for _, observed := range result.Observation.Relations {
		if strings.TrimSpace(observed.From) == "" || strings.TrimSpace(observed.To) == "" || strings.TrimSpace(observed.Kind) == "" {
			continue
		}
		relations = append(relations, HostRuntimeRelation{
			Schema: "xallet.runtime.relation.v1", From: observed.From, To: observed.To,
			Kind: observed.Kind, Evidence: append([]string(nil), observed.Evidence...),
			Confidence: observed.Confidence, ObservedByPackageID: packageID, ObservedAt: observedAt,
		})
	}
	sort.Slice(packages, func(i, j int) bool { return packages[i].ID < packages[j].ID })
	sort.Slice(installations, func(i, j int) bool { return installations[i].ID < installations[j].ID })
	sort.Slice(relations, func(i, j int) bool {
		if relations[i].From == relations[j].From {
			return relations[i].To < relations[j].To
		}
		return relations[i].From < relations[j].From
	})
	return packages, installations, relations, nil
}

// ObserveOCIPackages asks the independently scoped Container Manager Package
// for normalized OCI Package facts. Engine health and resource enumeration
// remain separate runtime concerns used by placement and Container state.
func (s *Supervisor) ObserveOCIPackages(ctx context.Context, observedAt time.Time) ([]HostRuntimePackage, error) {
	if s == nil || s.plugins == nil {
		return nil, fmt.Errorf("OCI Manager Package registry is unavailable")
	}
	manifest, invoker, ok := s.resolveObservedPackage("oci.containers", packageprotocol.RoleManager, "xallet.io/oci-observer")
	if !ok {
		return nil, fmt.Errorf("OCI observer Package is not installed")
	}
	packageID := manifest.ID
	identity, err := s.store.LocalIdentity()
	if err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	invocation := PluginInvocation{
		Operation: pluginprotocol.OperationObserve,
		Kind:      pluginprotocol.KindManager,
		PackageID: packageID,
		NodeID:    identity.NodeID,
		Load:      Manifest{ID: "package-observation:" + packageID, ItemID: packageID},
		Driver:    &Driver{Component: "oci-observer"},
	}
	invocation, err = admitPackageInvocation(invocation, invoker, packageprotocol.RoleManager)
	if err != nil {
		return nil, err
	}
	result, err := invoker.Invoke(ctx, invocation)
	if err != nil {
		return nil, err
	}
	if result.Observation == nil {
		return nil, fmt.Errorf("OCI observer returned no package observation")
	}
	packages := make([]HostRuntimePackage, 0, len(result.Observation.Packages))
	for _, observed := range result.Observation.Packages {
		if strings.TrimSpace(observed.ID) == "" {
			continue
		}
		roles := observedPackageRoles(observed.Roles, PackageRoleManager, PackageRoleBuilder)
		runtimeID := strings.TrimSpace(observed.RuntimeID)
		if runtimeID == "" {
			runtimeID = strings.TrimPrefix(observed.ID, "package:oci/")
		}
		packages = append(packages, HostRuntimePackage{
			Schema: "xallet.runtime.package.v1", ID: observed.ID, Name: observed.Name,
			Roles: roles, SourceKind: firstNonEmpty(observed.SourceKind, "engine"),
			RuntimeID: EngineID(runtimeID), Version: observed.Version,
			Capabilities: uniqueSortedStrings(observed.Capabilities), Ownership: "observed",
			Status: observed.Status, ObservedByPackageID: packageID, ObservedAt: observedAt,
		})
	}
	sort.Slice(packages, func(i, j int) bool { return packages[i].ID < packages[j].ID })
	return packages, nil
}

// ObserveVirtualizerPackages asks the independently scoped virtualizer
// Organizer Package for normalized guest-Computer capabilities.
func (s *Supervisor) ObserveVirtualizerPackages(ctx context.Context, observedAt time.Time) ([]HostRuntimePackage, []HostRuntimeRelation, error) {
	if s == nil || s.plugins == nil {
		return nil, nil, fmt.Errorf("virtualizer Organizer Package registry is unavailable")
	}
	manifest, invoker, ok := s.resolveObservedPackage("computer.guest.lifecycle", packageprotocol.RoleOrganizer, "xallet.io/virtualizer-observer")
	if !ok {
		return nil, nil, fmt.Errorf("virtualizer observer Package is not installed")
	}
	packageID := manifest.ID
	identity, err := s.store.LocalIdentity()
	if err != nil {
		return nil, nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	invocation := PluginInvocation{
		Operation: pluginprotocol.OperationObserve,
		Kind:      pluginprotocol.KindVirtualizer,
		PackageID: packageID,
		NodeID:    identity.NodeID,
		Load:      Manifest{ID: "package-observation:" + packageID, ItemID: packageID},
		Driver:    &Driver{Component: "virtualizer-observer"},
	}
	invocation, err = admitPackageInvocation(invocation, invoker, packageprotocol.RoleOrganizer)
	if err != nil {
		return nil, nil, err
	}
	result, err := invoker.Invoke(ctx, invocation)
	if err != nil {
		return nil, nil, err
	}
	if result.Observation == nil {
		return nil, nil, fmt.Errorf("virtualizer observer returned no package observation")
	}
	packages := make([]HostRuntimePackage, 0, len(result.Observation.Packages))
	for _, observed := range result.Observation.Packages {
		if strings.TrimSpace(observed.ID) == "" {
			continue
		}
		packages = append(packages, HostRuntimePackage{
			Schema: "xallet.runtime.package.v1", ID: observed.ID, Name: observed.Name,
			Roles:      observedPackageRoles(observed.Roles, PackageRoleOrganizer),
			SourceKind: firstNonEmpty(observed.SourceKind, "virtualization"), Version: observed.Version,
			Capabilities: uniqueSortedStrings(observed.Capabilities), Ownership: "observed",
			Status: observed.Status, ObservedByPackageID: packageID, ObservedAt: observedAt,
		})
	}
	relations := make([]HostRuntimeRelation, 0, len(result.Observation.Relations))
	for _, observed := range result.Observation.Relations {
		if strings.TrimSpace(observed.From) == "" || strings.TrimSpace(observed.To) == "" || strings.TrimSpace(observed.Kind) == "" {
			continue
		}
		relations = append(relations, HostRuntimeRelation{
			Schema: "xallet.runtime.relation.v1", From: observed.From, To: observed.To,
			Kind: observed.Kind, Evidence: append([]string(nil), observed.Evidence...),
			Confidence: observed.Confidence, ObservedByPackageID: packageID, ObservedAt: observedAt,
		})
	}
	sort.Slice(packages, func(i, j int) bool { return packages[i].ID < packages[j].ID })
	sort.Slice(relations, func(i, j int) bool { return relations[i].From < relations[j].From })
	return packages, relations, nil
}

func observedPackageRoles(values []string, defaults ...PackageRole) []PackageRole {
	roles := make([]PackageRole, 0, len(values))
	for _, value := range values {
		role := PackageRole(strings.ToLower(strings.TrimSpace(value)))
		switch role {
		case PackageRoleOrganizer, PackageRoleManager, PackageRoleBuilder, PackageRoleWorker:
			if !packageRolePresent(roles, role) {
				roles = append(roles, role)
			}
		}
	}
	if len(roles) == 0 {
		roles = append(roles, defaults...)
	}
	return roles
}
