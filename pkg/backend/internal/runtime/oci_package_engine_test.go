package runtime

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	packageprotocol "github.com/xallet/xallet/protocol"
	ociProtocol "github.com/xallet/xallet/protocol/oci"
	pluginprotocol "github.com/xallet/xallet/protocol/plugin"
	secretdelivery "github.com/xallet/xallet/protocol/secretdelivery"
)

type recordingOCIPlugin struct {
	invocations []PluginInvocation
}

func (p *recordingOCIPlugin) ID() string { return "xallet.io/oci-manager" }

func (p *recordingOCIPlugin) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: p.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Kinds:        []pluginprotocol.Kind{pluginprotocol.KindManager},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityRemove, pluginprotocol.CapabilityObserve},
		SecretRefs: []packageprotocol.SecretReference{{
			Name: secretdelivery.ReferenceName, Capability: secretdelivery.Capability,
		}},
	}
}

func (p *recordingOCIPlugin) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingOCIPlugin) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingOCIPlugin) Invoke(_ context.Context, invocation PluginInvocation) (pluginprotocol.Result, error) {
	p.invocations = append(p.invocations, invocation)
	var request ociProtocol.Request
	if err := json.Unmarshal(invocation.Intent, &request); err != nil {
		return pluginprotocol.Result{}, err
	}
	response := ociProtocol.Response{Protocol: ociProtocol.Version, RequestID: request.RequestID, OK: true}
	if request.Operation == ociProtocol.OperationProbe {
		response.Engine = &ociProtocol.EngineObservation{
			EngineID: request.EngineID, Available: true, Health: "healthy", Version: "package-version",
			Platform: "linux/amd64", Interfaces: []string{"xri"}, Capabilities: []string{"oci.containers"}, ObservedAt: time.Now().UTC(),
		}
	} else if request.Operation == ociProtocol.OperationInspect {
		response.State = &ociProtocol.InstanceState{Exists: true, Running: true, Status: "running", Healthy: true, Health: "healthy"}
	} else {
		response.Instance = &ociProtocol.EngineInstance{ID: "container-native-id", EngineID: request.EngineID}
	}
	payload, _ := json.Marshal(response)
	return pluginprotocol.Result{Payload: payload}, nil
}

func registeredOCISecretDelivery(t *testing.T, plugin *recordingOCIPlugin) (*runtimeSecretDeliveryBroker, string) {
	t.Helper()
	broker := newRuntimeSecretDeliveryBroker()
	session, err := broker.RegisterPackage(plugin.ID())
	if err != nil {
		t.Fatal(err)
	}
	return broker, session
}

type countingEngineProbe struct {
	calls int
}

func (p *countingEngineProbe) ID() EngineID { return EngineDocker }

func (p *countingEngineProbe) Probe(context.Context) EngineInventory {
	p.calls++
	return EngineInventory{EngineID: EngineDocker, Available: true}
}

func TestPackageContainerEngineKeepsSecretValuesOutsideIntent(t *testing.T) {
	plugin := &recordingOCIPlugin{}
	broker, session := registeredOCISecretDelivery(t, plugin)
	engine := newPackageContainerEngine(plugin, plugin.ID(), EngineDocker, broker)
	if engine == nil {
		t.Fatal("expected Package-backed Container engine")
	}
	instance, err := engine.Create(context.Background(), InstanceSpec{
		Name: "web", Image: "example/web:latest", ContainerID: "container:xallet/load/test",
		Environment:          map[string]string{"MODE": "test"},
		SensitiveEnvironment: map[string]string{"API_TOKEN": "do-not-log"},
	})
	if err != nil {
		t.Fatalf("create through Package: %v", err)
	}
	if instance.ID != "container-native-id" || len(plugin.invocations) != 1 {
		t.Fatalf("unexpected Package invocation: %+v", plugin.invocations)
	}
	if string(plugin.invocations[0].Intent) == "" || strings.Contains(string(plugin.invocations[0].Intent), "do-not-log") {
		t.Fatalf("secret value leaked into OCI intent: %s", plugin.invocations[0].Intent)
	}
	if len(plugin.invocations[0].SecretEnvironment) != 0 {
		t.Fatalf("secret value crossed the ordinary Package invocation: %+v", plugin.invocations[0].SecretEnvironment)
	}
	var request ociProtocol.Request
	if err := json.Unmarshal(plugin.invocations[0].Intent, &request); err != nil {
		t.Fatal(err)
	}
	if request.Instance == nil || len(request.Instance.SecretEnvironmentKeys) != 1 || request.Instance.SecretEnvironmentKeys[0] != "API_TOKEN" {
		t.Fatalf("secret name was not represented in the neutral contract: %+v", request.Instance)
	}
	if len(request.SecretDeliveries) != 1 || request.SecretDeliveries[0].EnvironmentKey != "API_TOKEN" || strings.Contains(request.SecretDeliveries[0].Handle, "do-not-log") {
		t.Fatalf("secret delivery reference was not opaque and key-scoped: %+v", request.SecretDeliveries)
	}
	if len(plugin.invocations[0].SecretRefs) != 1 || plugin.invocations[0].SecretRefs[0].Name != secretdelivery.ReferenceName {
		t.Fatalf("runtime secret delivery was not declared on the Package invocation: %+v", plugin.invocations[0].SecretRefs)
	}
	resolved := broker.Resolve(context.Background(), secretdelivery.NewRequest("verify", plugin.ID(), session, request.SecretDeliveries[0].Handle))
	if !resolved.OK || resolved.Value != "do-not-log" {
		t.Fatalf("selected Package could not resolve its opaque secret delivery: %+v", resolved)
	}
	if request.ContainerID != "container:xallet/load/test" || plugin.invocations[0].ContainerID != request.ContainerID {
		t.Fatalf("Xallet Container identity was not carried across the Manager boundary: request=%q invocation=%q", request.ContainerID, plugin.invocations[0].ContainerID)
	}
}

func TestPackageContainerEngineFailsClosedWithoutSecretDelivery(t *testing.T) {
	plugin := &recordingOCIPlugin{}
	engine := newPackageContainerEngine(plugin, plugin.ID(), EngineDocker)
	_, err := engine.Create(context.Background(), InstanceSpec{
		Name: "web", Image: "example/web:latest", SensitiveEnvironment: map[string]string{"API_TOKEN": "do-not-log"},
	})
	if err == nil || !strings.Contains(err.Error(), "secret delivery") {
		t.Fatalf("persistent OCI Manager accepted a secret without dedicated delivery: %v", err)
	}
	if len(plugin.invocations) != 0 {
		t.Fatalf("secret-bearing OCI request crossed the ordinary Package boundary: %+v", plugin.invocations)
	}
}

func TestPackageContainerEngineCarriesContainerIdentityAcrossLifecycle(t *testing.T) {
	plugin := &recordingOCIPlugin{}
	engine := newPackageContainerEngine(plugin, plugin.ID(), EngineDocker)
	containerID := "container:xallet/load/lifecycle"
	instance, err := engine.Create(context.Background(), InstanceSpec{
		Name: "lifecycle", Image: "example/worker:1", ContainerID: containerID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if instance.ContainerID != containerID {
		t.Fatalf("Create did not retain Xallet Container identity: %+v", instance)
	}
	if err := engine.Start(context.Background(), instance); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Inspect(context.Background(), instance); err != nil {
		t.Fatal(err)
	}
	if len(plugin.invocations) != 3 {
		t.Fatalf("unexpected invocation count: %d", len(plugin.invocations))
	}
	for _, invocation := range plugin.invocations {
		var request ociProtocol.Request
		if err := json.Unmarshal(invocation.Intent, &request); err != nil {
			t.Fatal(err)
		}
		if request.ContainerID != containerID || invocation.ContainerID != containerID {
			t.Fatalf("Container identity was lost at %s: request=%q invocation=%q", request.Operation, request.ContainerID, invocation.ContainerID)
		}
	}
}

func TestManagedWorkerRunsInsideContainerThroughSelectedManagerPackage(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	manager := &recordingOCIPlugin{}
	supervisor.plugins.Register(manager)
	manifest := PluginManifest{
		ID: manager.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleManager}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindManager},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityRemove, pluginprotocol.CapabilityObserve},
		Provides:     []string{"container.lifecycle"},
	}
	supervisor.configureContainerManagerPackagesLocked([]PluginManifest{manifest})
	supervisor.SetOCIPackageFallback(false)
	if supervisor.ociManagerPackageID != manager.ID() {
		t.Fatalf("selected OCI Manager Package = %q, want %q", supervisor.ociManagerPackageID, manager.ID())
	}

	load := Manifest{
		ID: "container-worker-load", ServiceID: "container-worker",
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{
			Kind: DriverOCI, Image: "example/worker:1", PullPolicy: "never",
			Engine: EnginePlacement{Pin: EngineDocker},
		}}},
	}
	if _, err := store.RegisterRuntimeManifest(load); err != nil {
		t.Fatal(err)
	}
	state, err := supervisor.Start(context.Background(), load)
	if err != nil {
		t.Fatalf("start Worker inside Manager-created Container: %v", err)
	}
	if state.Status != StatusRunning {
		t.Fatalf("Container Worker did not reach running state: %+v", state)
	}
	defer func() {
		if _, stopErr := supervisor.Stop(context.Background(), load); stopErr != nil {
			t.Errorf("stop Manager-created Container Worker: %v", stopErr)
		}
	}()

	record, err := store.GetPocketRuntime(load.ID)
	if err != nil || record.Status != PocketRunning || len(record.Loads) != 1 {
		t.Fatalf("expected one running Container Worker runtime: record=%+v err=%v", record, err)
	}
	if record.Loads[0].EngineID != EngineDocker || record.Loads[0].EngineNativeID != "container-native-id" || record.Loads[0].Status != LoadRunning {
		t.Fatalf("Container Worker lost its Manager-created Container identity: %+v", record.Loads)
	}
	if record.Loads[0].ContainerID != containerIDForLoad(record.Loads[0].LoadID) {
		t.Fatalf("Container Worker lost its stable Xallet Container identity: %+v", record.Loads[0])
	}
	observed, err := supervisor.pocketController.Observe(context.Background(), load.ID)
	if err != nil || len(observed.Loads) != 1 || observed.Loads[0].Status != LoadRunning {
		t.Fatalf("Container Worker observation did not remain healthy: record=%+v err=%v", observed, err)
	}

	var createInvocation *PluginInvocation
	for index := range manager.invocations {
		invocation := &manager.invocations[index]
		var request ociProtocol.Request
		if json.Unmarshal(invocation.Intent, &request) == nil && request.Operation == ociProtocol.OperationCreate {
			createInvocation = invocation
			break
		}
	}
	if createInvocation == nil || createInvocation.PackageID != manager.ID() {
		t.Fatalf("Container creation did not cross the selected Manager Package: %+v", manager.invocations)
	}
	var createRequest ociProtocol.Request
	if err := json.Unmarshal(createInvocation.Intent, &createRequest); err != nil {
		t.Fatal(err)
	}
	if createRequest.ContainerID != record.Loads[0].ContainerID || createInvocation.ContainerID != record.Loads[0].ContainerID {
		t.Fatalf("Container identity did not cross the composed Manager boundary: request=%q invocation=%q load=%q", createRequest.ContainerID, createInvocation.ContainerID, record.Loads[0].ContainerID)
	}
}

func TestConfiguredOCIManagerPackageOverridesAndRestoresEngine(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	plugin := &recordingOCIPlugin{}
	supervisor.plugins.Register(plugin)
	manifest := PluginManifest{
		ID: plugin.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleManager}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindManager},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityRemove, pluginprotocol.CapabilityObserve},
		Provides:     []string{"container.lifecycle"},
	}
	supervisor.configureContainerManagerPackagesLocked([]PluginManifest{manifest})
	selected, ok := supervisor.containerEngines.Get(EngineDocker)
	if !ok {
		t.Fatal("configured OCI Manager did not provide Docker XRI")
	}
	if _, ok := selected.(*packageContainerEngine); !ok {
		t.Fatalf("selected engine is not Package-backed: %T", selected)
	}

	supervisor.configureContainerManagerPackagesLocked(nil)
	restored, ok := supervisor.containerEngines.Get(EngineDocker)
	if !ok {
		t.Fatal("base Docker XRI was not restored")
	}
	if _, ok := restored.(*packageContainerEngine); ok {
		t.Fatal("removed OCI Manager remained active")
	}
}

func TestOCIManagerPackageOwnsEngineInventoryProbe(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	plugin := &recordingOCIPlugin{}
	supervisor.plugins.Register(plugin)
	manifest := PluginManifest{
		ID: plugin.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleManager}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindManager},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityRemove, pluginprotocol.CapabilityObserve},
		Provides:     []string{"container.lifecycle"},
	}
	supervisor.configureContainerManagerPackagesLocked([]PluginManifest{manifest})
	supervisor.SetOCIPackageFallback(false)
	inventories := supervisor.ProbeEngineInventory(context.Background())
	if len(inventories) != 3 || len(plugin.invocations) != 3 || inventories[0].Version != "package-version" {
		t.Fatalf("OCI Manager did not own typed engine probe: inventories=%+v invocations=%+v", inventories, plugin.invocations)
	}
}

func TestExplicitCompositionDoesNotDirectlyProbeOCIEngine(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	probe := &countingEngineProbe{}
	supervisor.SetOCIRuntime(NewEngineRegistry(probe), NewContainerEngineRegistry())
	supervisor.SetOCIPackageFallback(false)
	if inventories := supervisor.ProbeEngineInventory(context.Background()); len(inventories) != 0 {
		t.Fatalf("explicit composition unexpectedly exposed direct OCI inventory: %+v", inventories)
	}
	if probe.calls != 0 {
		t.Fatalf("explicit composition bypassed OCI Manager boundary with %d direct probe calls", probe.calls)
	}
}

func TestExplicitCompositionDoesNotExposeNativeOCIExecutionFallback(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	supervisor.SetOCIPackageFallback(false)
	if _, ok := supervisor.containerEngines.Get(EngineDocker); ok {
		t.Fatal("explicit composition exposed the built-in Docker execution adapter")
	}
	if engines := supervisor.containerEngines.List(); len(engines) != 0 {
		t.Fatalf("explicit composition exposed native Container adapters: %+v", engines)
	}
}

func TestExecutableOCIManagerPackageUsesPersistentIPC(t *testing.T) {
	binary := executablePackageForTest(t, "xallet-package-oci-manager")
	root := packageIPCWorkspaceForTest(t)
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(root, HostDesktop, store, nil)
	manifest := PluginManifest{
		ID: "xallet.io/oci-manager", Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleManager}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindManager},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceAction, pluginprotocol.SurfaceObservation},
		Capabilities: []string{"apply", "remove", "observe", "health"},
		Provides:     []string{"container.lifecycle", "container.create", "container.supervise", "oci.containers"},
		SecretRefs: []packageprotocol.SecretReference{{
			Name: secretdelivery.ReferenceName, Capability: secretdelivery.Capability,
		}},
		Executable: binary, Transport: "ipc",
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := supervisor.ConfigurePlugins(ctx, root, []PluginManifest{manifest}); err != nil {
		t.Fatalf("start executable OCI Manager Package: %v", err)
	}
	t.Cleanup(func() {
		shutdownContext, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()
		if err := supervisor.Shutdown(shutdownContext); err != nil {
			t.Errorf("stop executable OCI Manager Package: %v", err)
		}
	})

	endpoint, err := packageIPCEndpoint(root, manifest.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(endpoint); err != nil {
		t.Fatalf("OCI Manager Package IPC endpoint was not created: %v; lifecycle=%+v", err, supervisor.PluginLifecycleStates())
	}
	configured, found := supervisor.plugins.Get(manifest.ID)
	process, isProcess := configured.(*ProcessPlugin)
	secretEndpoint, endpointErr := packageIPCEndpoint(root, secretDeliveryFacadeID)
	if endpointErr != nil {
		t.Fatal(endpointErr)
	}
	if !found || !isProcess {
		t.Fatalf("OCI Manager did not retain a process-backed Package: %T", configured)
	}
	if process.environment[secretdelivery.EndpointEnvironment] != secretEndpoint || process.environment[secretdelivery.SessionEnvironment] == "" {
		t.Fatalf("OCI Manager did not receive declared secret-delivery startup bindings: env=%+v", process.environment)
	}
	if _, err := os.Stat(secretEndpoint); err != nil {
		t.Fatalf("declared runtime secret delivery facade was not started: %v", err)
	}
	lifecycle, err := supervisor.CheckPluginHealth(ctx, manifest.ID)
	if err != nil || lifecycle.Status != PluginStatusReady || !lifecycle.Ready || lifecycle.Health != "ready" {
		t.Fatalf("OCI Manager Package did not answer health over persistent IPC: state=%+v err=%v", lifecycle, err)
	}

	shutdownContext, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()
	if err := supervisor.Shutdown(shutdownContext); err != nil {
		t.Fatalf("shutdown executable OCI Manager Package: %v", err)
	}
	if _, err := os.Stat(endpoint); !os.IsNotExist(err) {
		t.Fatalf("OCI Manager Package IPC endpoint survived shutdown: err=%v", err)
	}
	if _, err := os.Stat(secretEndpoint); !os.IsNotExist(err) {
		t.Fatalf("secret delivery facade survived shutdown: err=%v", err)
	}
}

// TestExecutableOCIManagerRunsRealContainer exercises the complete composed
// path when a local engine and an already-present image are supplied. It is
// opt-in because CI and developer machines commonly have no container daemon;
// the test must never pull an image or start a machine implicitly.
func TestExecutableOCIManagerRunsRealContainer(t *testing.T) {
	image := strings.TrimSpace(os.Getenv("XALLET_TEST_OCI_IMAGE"))
	if image == "" {
		t.Skip("set XALLET_TEST_OCI_IMAGE to run the physical OCI acceptance test")
	}
	engineID := EngineID(strings.ToLower(strings.TrimSpace(os.Getenv("XALLET_TEST_OCI_ENGINE"))))
	if engineID == "" {
		engineID = EnginePodman
	}
	if engineID != EngineDocker && engineID != EnginePodman {
		t.Skipf("physical OCI acceptance supports Docker or Podman, not %q", engineID)
	}
	binary := engineBinary(engineID)
	if _, err := exec.LookPath(binary); err != nil {
		t.Skipf("OCI engine binary %q is unavailable: %v", binary, err)
	}
	probeContext, probeCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer probeCancel()
	if err := exec.CommandContext(probeContext, binary, "info").Run(); err != nil {
		t.Skipf("OCI engine %s is not running: %v", engineID, err)
	}
	imageCheckArgs := []string{"image", "inspect", image}
	if engineID == EnginePodman {
		imageCheckArgs = []string{"image", "exists", image}
	}
	if err := exec.CommandContext(probeContext, binary, imageCheckArgs...).Run(); err != nil {
		t.Skipf("OCI test image %q is not already present: %v", image, err)
	}

	packageBinary := executablePackageForTest(t, "xallet-package-oci-manager")
	root := packageIPCWorkspaceForTest(t)
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(root, HostDesktop, store, nil)
	manifest := PluginManifest{
		ID: "xallet.io/oci-manager", Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleManager}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindManager},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceAction, pluginprotocol.SurfaceObservation},
		Capabilities: []string{"apply", "remove", "observe", "health"},
		Provides:     []string{"container.lifecycle", "container.create", "container.supervise", "oci.containers"},
		Executable:   packageBinary, Transport: "ipc",
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if err := supervisor.ConfigurePlugins(ctx, root, []PluginManifest{manifest}); err != nil {
		t.Fatalf("start executable OCI Manager Package: %v", err)
	}
	supervisor.SetOCIPackageFallback(false)
	t.Cleanup(func() {
		cleanupContext, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanupCancel()
		if _, err := supervisor.Stop(cleanupContext, loadForRealOCIAcceptance(image, engineID)); err != nil && !strings.Contains(err.Error(), "not running") {
			t.Logf("stop physical OCI Worker: %v", err)
		}
		if err := supervisor.Shutdown(cleanupContext); err != nil {
			t.Errorf("shutdown executable OCI Manager Package: %v", err)
		}
	})

	load := loadForRealOCIAcceptance(image, engineID)
	if _, err := store.RegisterRuntimeManifest(load); err != nil {
		t.Fatal(err)
	}
	state, err := supervisor.Start(ctx, load)
	if err != nil {
		t.Fatalf("run Worker through executable OCI Manager Package: %v; state=%+v", err, state)
	}
	if state.Status != StatusRunning {
		t.Fatalf("physical Worker did not reach running state: %+v", state)
	}
	record, err := store.GetPocketRuntime(load.ID)
	if err != nil || len(record.Loads) != 1 || record.Loads[0].EngineID != engineID || record.Loads[0].EngineNativeID == "" || record.Loads[0].Status != LoadRunning {
		t.Fatalf("physical Worker lost Manager-created Container identity: record=%+v err=%v", record, err)
	}
	inspectContext, inspectCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer inspectCancel()
	if err := exec.CommandContext(inspectContext, binary, "inspect", record.Loads[0].EngineNativeID).Run(); err != nil {
		t.Fatalf("native engine cannot inspect Manager-created Container %q: %v", record.Loads[0].EngineNativeID, err)
	}
	if _, err := supervisor.Stop(ctx, load); err != nil {
		t.Fatalf("stop physical Worker through executable OCI Manager Package: %v", err)
	}
}

func loadForRealOCIAcceptance(image string, engineID EngineID) Manifest {
	return Manifest{
		ID: "physical-container-worker", ServiceID: "physical-container-worker",
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{
			Kind: DriverOCI, Image: image, PullPolicy: "never",
			Command: "sh", Args: []string{"-c", "sleep 60"},
			Engine: EnginePlacement{Pin: engineID},
		}}},
	}
}

func TestPackageContainerEngineForwardsExtendedOCIProviderSurface(t *testing.T) {
	plugin := &recordingOCIPlugin{}
	broker, session := registeredOCISecretDelivery(t, plugin)
	engine := newPackageContainerEngine(plugin, plugin.ID(), EngineDocker, broker)
	ctx := context.Background()
	instance := EngineInstance{ID: "container-native-id", EngineID: EngineDocker}

	if err := engine.(ContainerNetworkManager).EnsureNetwork(ctx, "xallet-net", NetworkSpec{Driver: "bridge"}); err != nil {
		t.Fatal(err)
	}
	if err := engine.(ContainerNetworkManager).ConnectNetwork(ctx, instance, "xallet-net", []string{"web"}); err != nil {
		t.Fatal(err)
	}
	if err := engine.(ContainerNetworkManager).RemoveNetwork(ctx, "xallet-net"); err != nil {
		t.Fatal(err)
	}
	if err := engine.(ContainerVolumeManager).EnsureVolume(ctx, "xallet-data", map[string]string{"xallet.core": "data"}); err != nil {
		t.Fatal(err)
	}
	if err := engine.(ContainerVolumeManager).RemoveVolume(ctx, "xallet-data"); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.(ContainerOperator).Exec(ctx, instance, []string{"true"}); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.(ContainerOperator).Stats(ctx, instance); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.(ContainerOperator).Events(ctx, "1", "2"); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.(ContainerOperator).PruneImages(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.(ContainerOperator).PruneVolumes(ctx); err != nil {
		t.Fatal(err)
	}
	if err := engine.(ContainerRegistryAuthenticator).Login(ctx, "registry.example", "alice", "do-not-log"); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.(ContainerResourceLister).ListContainers(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.(ContainerResourceLister).ListNetworks(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.(ContainerResourceLister).ListVolumes(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.(ContainerObserver).ListObservedContainers(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.(ContainerNetworkObserver).ListObservedNetworks(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.(ContainerVolumeObserver).ListObservedVolumes(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.(PocketContainerLister).ListPocketContainers(ctx, "app-1"); err != nil {
		t.Fatal(err)
	}

	if len(plugin.invocations) != 18 {
		t.Fatalf("unexpected invocation count: %d", len(plugin.invocations))
	}
	for _, invocation := range plugin.invocations {
		if strings.Contains(string(invocation.Intent), "do-not-log") {
			t.Fatalf("secret or unexpected credential material crossed OCI intent: %+v", invocation)
		}
	}
	var loginRequest ociProtocol.Request
	if err := json.Unmarshal(plugin.invocations[10].Intent, &loginRequest); err != nil {
		t.Fatal(err)
	}
	if len(plugin.invocations[10].SecretEnvironment) != 0 || len(loginRequest.SecretDeliveries) != 1 || loginRequest.SecretDeliveries[0].EnvironmentKey != "XALLET_OCI_REGISTRY_PASSWORD" {
		t.Fatalf("registry password did not use opaque runtime delivery: invocation=%+v request=%+v", plugin.invocations[10], loginRequest)
	}
	resolved := broker.Resolve(ctx, secretdelivery.NewRequest("verify-login", plugin.ID(), session, loginRequest.SecretDeliveries[0].Handle))
	if !resolved.OK || resolved.Value != "do-not-log" {
		t.Fatalf("registry password was not bound to the selected Package: %+v", resolved)
	}
}
