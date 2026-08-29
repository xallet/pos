package runtime

import (
	"context"
	"fmt"
	"sort"
	"strings"

	ociProtocol "github.com/akive/xallet/backend/protocol/oci"
	"github.com/akive/xallet/backend/sdk/ociruntime"
)

type InstanceSpec struct {
	Name string
	// ContainerID is assigned by xalletd and is distinct from the provider's
	// native Container ID returned by Create.
	ContainerID          string
	ApplicationID        string
	ServiceID            string
	Image                string
	Platform             string
	Command              []string
	Environment          map[string]string
	SensitiveEnvironment map[string]string
	ExtraHosts           map[string]string
	Endpoints            map[string]EndpointSpec
	Volumes              []VolumeSpec
	Networks             []string
	NetworkAliases       []string
	Resources            ResourceSpec
	Devices              []DeviceSpec
	Health               *ContainerHealthSpec
	User                 string
	WorkingDir           string
	ReadOnly             bool
	Init                 bool
	Privileged           bool
	CapAdd               []string
	SecurityOpt          []string
	RunArgs              []string
	PreStartCommands     []string
	PostStartCommands    []string
}

type EngineInstance struct {
	ID          string
	EngineID    EngineID
	ContainerID string
}

type EngineInstanceState struct {
	Exists  bool
	Running bool
	Status  string
	Healthy bool
	Health  string
}

type XRIOperation string

const (
	XRIOperationPull    XRIOperation = "pull"
	XRIOperationBuild   XRIOperation = "build"
	XRIOperationCreate  XRIOperation = "create"
	XRIOperationStart   XRIOperation = "start"
	XRIOperationObserve XRIOperation = "observe"
	XRIOperationLogs    XRIOperation = "logs"
	XRIOperationExec    XRIOperation = "exec"
	XRIOperationStop    XRIOperation = "stop"
	XRIOperationRemove  XRIOperation = "remove"
)

// XRI is the provider-neutral runtime boundary for OCI-style Loads. Xallet
// owns desired state and placement; an XRI provider owns image, instance, and
// process mechanics for one execution engine.
type XRI interface {
	ID() EngineID
	Pull(context.Context, string, string) error
	Build(context.Context, string, ImageBuildSpec, string) error
	Create(context.Context, InstanceSpec) (EngineInstance, error)
	Start(context.Context, EngineInstance) error
	Stop(context.Context, EngineInstance, int) error
	Remove(context.Context, EngineInstance) error
	Logs(context.Context, EngineInstance, int) (string, error)
	Inspect(context.Context, EngineInstance) (EngineInstanceState, error)
}

// XRICapabilityProvider is optional for compatibility with existing engines.
// Providers that implement it let xalletd reject an unsupported lifecycle
// operation before mutating provider state.
type XRICapabilityProvider interface {
	XRICapabilities() []XRIOperation
}

func requireXRIOperation(engine ContainerEngine, operation XRIOperation) error {
	provider, ok := engine.(XRICapabilityProvider)
	if !ok {
		return nil
	}
	for _, supported := range provider.XRICapabilities() {
		if supported == operation {
			return nil
		}
	}
	return fmt.Errorf("XRI provider %s does not support %s", engine.ID(), operation)
}

// ContainerEngine is kept as the concrete compatibility name used by the
// existing controller and tests. Every container engine is an XRI provider.
type ContainerEngine interface {
	XRI
}

// XNI is the network attachment boundary. Network identity and policy remain
// Xallet-owned while the provider translates them to engine-local primitives.
type XNI interface {
	EnsureNetwork(context.Context, string, NetworkSpec) error
	ConnectNetwork(context.Context, EngineInstance, string, []string) error
	RemoveNetwork(context.Context, string) error
}

type ContainerNetworkManager interface {
	XNI
}

// XSI is the storage attachment boundary. The logical volume record and
// lifecycle policy live in Xallet; the provider owns native volume operations.
type XSI interface {
	EnsureVolume(context.Context, string, map[string]string) error
	RemoveVolume(context.Context, string) error
}

type ContainerVolumeManager interface {
	XSI
}

type ContainerOperator interface {
	Exec(context.Context, EngineInstance, []string) (string, error)
	Stats(context.Context, EngineInstance) (map[string]string, error)
	Events(context.Context, string, string) (string, error)
	PruneImages(context.Context) (string, error)
	PruneVolumes(context.Context) (string, error)
}

type ContainerRegistryAuthenticator interface {
	Login(context.Context, string, string, string) error
}

// ContainerResourceLister lists engine resources owned by Xallet (labelled
// co.xallet.managed=true).
type ContainerResourceLister interface {
	ListContainers(context.Context) ([]string, error)
	ListNetworks(context.Context) ([]string, error)
	ListVolumes(context.Context) ([]string, error)
}

// ContainerObserver lists every container an engine can safely observe.
type ContainerObserver interface {
	ListObservedContainers(context.Context) ([]string, error)
}

type ContainerNetworkObserver interface {
	ListObservedNetworks(context.Context) ([]string, error)
}

type ContainerVolumeObserver interface {
	ListObservedVolumes(context.Context) ([]string, error)
}

type PocketContainerLister interface {
	ListPocketContainers(context.Context, string) ([]string, error)
}

// CLIContainerEngine is the development fallback adapter. Docker, Podman, and
// Apple Container command construction lives in the public ociruntime SDK;
// this type only maps runtime intent to the versioned OCI protocol.
type CLIContainerEngine struct {
	id       EngineID
	executor ociruntime.Executor
}

func NewCLIContainerEngine(id EngineID, runner ProbeCommandRunner) *CLIContainerEngine {
	return &CLIContainerEngine{
		id:       id,
		executor: ociruntime.New(ociruntime.Config{Runner: runner}),
	}
}

func (e *CLIContainerEngine) ID() EngineID {
	return e.id
}

func (e *CLIContainerEngine) XRICapabilities() []XRIOperation {
	return []XRIOperation{
		XRIOperationPull, XRIOperationBuild, XRIOperationCreate,
		XRIOperationStart, XRIOperationObserve, XRIOperationLogs,
		XRIOperationExec,
		XRIOperationStop, XRIOperationRemove,
	}
}

func (e *CLIContainerEngine) Pull(ctx context.Context, image, platform string) error {
	request := ociProtocol.NewRequest("pull:"+string(e.id), string(e.id), ociProtocol.OperationPull)
	request.Image, request.Platform = image, platform
	_, err := e.invoke(ctx, request, nil)
	return err
}

func (e *CLIContainerEngine) Build(ctx context.Context, image string, build ImageBuildSpec, platform string) error {
	request := ociProtocol.NewRequest("build:"+string(e.id), string(e.id), ociProtocol.OperationBuild)
	request.Image = image
	request.Build = &ociProtocol.BuildSpec{
		Context: build.Context, File: build.File, Target: build.Target,
		Args: cloneStringMap(build.Args), Platform: firstNonEmpty(platform, build.Platform),
	}
	_, err := e.invoke(ctx, request, nil)
	return err
}

func (e *CLIContainerEngine) Create(ctx context.Context, spec InstanceSpec) (EngineInstance, error) {
	request := ociProtocol.NewRequest("create:"+spec.Name, string(e.id), ociProtocol.OperationCreate)
	request.Instance = toOCIInstanceSpec(spec)
	response, err := e.invoke(ctx, request, spec.SensitiveEnvironment)
	if err != nil {
		return EngineInstance{}, err
	}
	if response.Instance == nil || strings.TrimSpace(response.Instance.ID) == "" {
		return EngineInstance{}, fmt.Errorf("OCI runtime returned no Container identity")
	}
	engineID := EngineID(response.Instance.EngineID)
	if engineID == "" {
		engineID = e.id
	}
	return EngineInstance{ID: response.Instance.ID, EngineID: engineID, ContainerID: spec.ContainerID}, nil
}

func (e *CLIContainerEngine) Start(ctx context.Context, instance EngineInstance) error {
	request := ociProtocol.NewRequest("start:"+instance.ID, string(e.id), ociProtocol.OperationStart)
	request.InstanceID = instance.ID
	_, err := e.invoke(ctx, request, nil)
	return err
}

func (e *CLIContainerEngine) Stop(ctx context.Context, instance EngineInstance, timeoutSeconds int) error {
	request := ociProtocol.NewRequest("stop:"+instance.ID, string(e.id), ociProtocol.OperationStop)
	request.InstanceID, request.Tail = instance.ID, timeoutSeconds
	_, err := e.invoke(ctx, request, nil)
	return err
}

func (e *CLIContainerEngine) Remove(ctx context.Context, instance EngineInstance) error {
	request := ociProtocol.NewRequest("remove:"+instance.ID, string(e.id), ociProtocol.OperationRemove)
	request.InstanceID = instance.ID
	_, err := e.invoke(ctx, request, nil)
	return err
}

func (e *CLIContainerEngine) Logs(ctx context.Context, instance EngineInstance, tail int) (string, error) {
	request := ociProtocol.NewRequest("logs:"+instance.ID, string(e.id), ociProtocol.OperationLogs)
	request.InstanceID, request.Tail = instance.ID, tail
	response, err := e.invoke(ctx, request, nil)
	return response.Logs, err
}

func (e *CLIContainerEngine) Inspect(ctx context.Context, instance EngineInstance) (EngineInstanceState, error) {
	request := ociProtocol.NewRequest("inspect:"+instance.ID, string(e.id), ociProtocol.OperationInspect)
	request.InstanceID = instance.ID
	response, err := e.invoke(ctx, request, nil)
	if err != nil {
		return EngineInstanceState{}, err
	}
	if response.State == nil {
		return EngineInstanceState{}, fmt.Errorf("OCI runtime returned no Container state")
	}
	return EngineInstanceState{
		Exists: response.State.Exists, Running: response.State.Running,
		Status: response.State.Status, Healthy: response.State.Healthy,
		Health: response.State.Health,
	}, nil
}

func (e *CLIContainerEngine) EnsureNetwork(ctx context.Context, name string, spec NetworkSpec) error {
	request := ociProtocol.NewRequest("ensure-network:"+name, string(e.id), ociProtocol.OperationEnsureNetwork)
	request.Name, request.NetworkSpec = name, toOCINetworkSpec(spec)
	_, err := e.invoke(ctx, request, nil)
	return err
}

func (e *CLIContainerEngine) ConnectNetwork(ctx context.Context, instance EngineInstance, network string, aliases []string) error {
	request := ociProtocol.NewRequest("connect-network:"+instance.ID+":"+network, string(e.id), ociProtocol.OperationConnectNetwork)
	request.InstanceID, request.Network, request.Aliases = instance.ID, network, append([]string(nil), aliases...)
	_, err := e.invoke(ctx, request, nil)
	return err
}

func (e *CLIContainerEngine) RemoveNetwork(ctx context.Context, name string) error {
	request := ociProtocol.NewRequest("remove-network:"+name, string(e.id), ociProtocol.OperationRemoveNetwork)
	request.Name = name
	_, err := e.invoke(ctx, request, nil)
	return err
}

func (e *CLIContainerEngine) EnsureVolume(ctx context.Context, name string, labels map[string]string) error {
	request := ociProtocol.NewRequest("ensure-volume:"+name, string(e.id), ociProtocol.OperationEnsureVolume)
	request.Name, request.Labels = name, cloneStringMap(labels)
	_, err := e.invoke(ctx, request, nil)
	return err
}

func (e *CLIContainerEngine) RemoveVolume(ctx context.Context, name string) error {
	request := ociProtocol.NewRequest("remove-volume:"+name, string(e.id), ociProtocol.OperationRemoveVolume)
	request.Name = name
	_, err := e.invoke(ctx, request, nil)
	return err
}

func (e *CLIContainerEngine) Exec(ctx context.Context, instance EngineInstance, command []string) (string, error) {
	request := ociProtocol.NewRequest("exec:"+instance.ID, string(e.id), ociProtocol.OperationExec)
	request.InstanceID, request.Args = instance.ID, append([]string(nil), command...)
	response, err := e.invoke(ctx, request, nil)
	return response.Output, err
}

func (e *CLIContainerEngine) Stats(ctx context.Context, instance EngineInstance) (map[string]string, error) {
	request := ociProtocol.NewRequest("stats:"+instance.ID, string(e.id), ociProtocol.OperationStats)
	request.InstanceID = instance.ID
	response, err := e.invoke(ctx, request, nil)
	return response.Stats, err
}

func (e *CLIContainerEngine) Events(ctx context.Context, since, until string) (string, error) {
	request := ociProtocol.NewRequest("events:"+since+":"+until, string(e.id), ociProtocol.OperationEvents)
	request.Since, request.Until = since, until
	response, err := e.invoke(ctx, request, nil)
	return response.Output, err
}

func (e *CLIContainerEngine) PruneImages(ctx context.Context) (string, error) {
	request := ociProtocol.NewRequest("prune-images", string(e.id), ociProtocol.OperationPruneImages)
	response, err := e.invoke(ctx, request, nil)
	return response.Output, err
}

func (e *CLIContainerEngine) PruneVolumes(ctx context.Context) (string, error) {
	request := ociProtocol.NewRequest("prune-volumes", string(e.id), ociProtocol.OperationPruneVolumes)
	response, err := e.invoke(ctx, request, nil)
	return response.Output, err
}

func (e *CLIContainerEngine) Login(ctx context.Context, registry, username, password string) error {
	if strings.TrimSpace(registry) == "" || strings.TrimSpace(username) == "" || password == "" {
		return fmt.Errorf("registry, username, and password are required")
	}
	key := "XALLET_OCI_REGISTRY_PASSWORD"
	request := ociProtocol.NewRequest("login:"+registry+":"+username, string(e.id), ociProtocol.OperationLogin)
	request.Registry, request.Username, request.PasswordEnvironmentKey = registry, username, key
	_, err := e.invoke(ctx, request, map[string]string{key: password})
	return err
}

func (e *CLIContainerEngine) ListContainers(ctx context.Context) ([]string, error) {
	return e.list(ctx, ociProtocol.OperationListContainers)
}

func (e *CLIContainerEngine) ListNetworks(ctx context.Context) ([]string, error) {
	return e.list(ctx, ociProtocol.OperationListNetworks)
}

func (e *CLIContainerEngine) ListVolumes(ctx context.Context) ([]string, error) {
	return e.list(ctx, ociProtocol.OperationListVolumes)
}

func (e *CLIContainerEngine) ListObservedContainers(ctx context.Context) ([]string, error) {
	return e.list(ctx, ociProtocol.OperationListObservedContainers)
}

func (e *CLIContainerEngine) ListObservedNetworks(ctx context.Context) ([]string, error) {
	return e.list(ctx, ociProtocol.OperationListObservedNetworks)
}

func (e *CLIContainerEngine) ListObservedVolumes(ctx context.Context) ([]string, error) {
	return e.list(ctx, ociProtocol.OperationListObservedVolumes)
}

func (e *CLIContainerEngine) ListPocketContainers(ctx context.Context, applicationID string) ([]string, error) {
	request := ociProtocol.NewRequest("list-pocket-containers:"+applicationID, string(e.id), ociProtocol.OperationListPocketContainers)
	request.FilterApplicationID = applicationID
	response, err := e.invoke(ctx, request, nil)
	return response.Items, err
}

func (e *CLIContainerEngine) list(ctx context.Context, operation ociProtocol.Operation) ([]string, error) {
	request := ociProtocol.NewRequest("list:"+string(operation), string(e.id), operation)
	response, err := e.invoke(ctx, request, nil)
	return response.Items, err
}

func (e *CLIContainerEngine) invoke(ctx context.Context, request ociProtocol.Request, secrets map[string]string) (ociProtocol.Response, error) {
	binary := ociruntime.DefaultBinaryFor(string(e.id))
	if binary == "" {
		return ociProtocol.Response{}, fmt.Errorf("unsupported container engine %s", e.id)
	}
	response, err := e.executor.Execute(ctx, request, binary, secrets)
	if err != nil {
		return response, fmt.Errorf("%s %s: %w", e.id, request.Operation, err)
	}
	if !response.OK {
		return response, fmt.Errorf("%s %s failed: %s", e.id, request.Operation, response.Error)
	}
	return response, nil
}

func createdContainerNativeID(engineID EngineID, output []byte, fallback string) string {
	if engineID != EngineDocker && engineID != EnginePodman {
		return fallback
	}
	value := strings.TrimSpace(string(output))
	if newline := strings.IndexByte(value, '\n'); newline >= 0 {
		value = strings.TrimSpace(value[:newline])
	}
	if len(value) < 12 {
		return fallback
	}
	for _, character := range value {
		if !((character >= '0' && character <= '9') || (character >= 'a' && character <= 'f')) {
			return fallback
		}
	}
	return value
}

type ContainerEngineRegistry struct {
	engines        map[EngineID]ContainerEngine
	packageEngines map[EngineID]ContainerEngine
	allowFallback  bool
}

func NewContainerEngineRegistry(engines ...ContainerEngine) *ContainerEngineRegistry {
	if len(engines) == 0 {
		engines = []ContainerEngine{
			NewCLIContainerEngine(EngineDocker, nil),
			NewCLIContainerEngine(EnginePodman, nil),
			NewCLIContainerEngine(EngineAppleContainer, nil),
		}
	}
	registry := &ContainerEngineRegistry{
		engines:        make(map[EngineID]ContainerEngine, len(engines)),
		packageEngines: map[EngineID]ContainerEngine{},
		allowFallback:  true,
	}
	for _, engine := range engines {
		registry.engines[engine.ID()] = engine
	}
	return registry
}

func (r *ContainerEngineRegistry) List() []ContainerEngine {
	if r == nil {
		return nil
	}
	byID := make(map[EngineID]ContainerEngine, len(r.engines)+len(r.packageEngines))
	for id, engine := range r.engines {
		byID[id] = engine
	}
	for id, engine := range r.packageEngines {
		byID[id] = engine
	}
	if !r.allowFallback {
		byID = make(map[EngineID]ContainerEngine, len(r.packageEngines))
		for id, engine := range r.packageEngines {
			byID[id] = engine
		}
	}
	ids := make([]EngineID, 0, len(byID))
	for id := range byID {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	engines := make([]ContainerEngine, 0, len(ids))
	for _, id := range ids {
		engines = append(engines, byID[id])
	}
	return engines
}

func (r *ContainerEngineRegistry) Get(id EngineID) (ContainerEngine, bool) {
	if r == nil {
		return nil, false
	}
	if engine, ok := r.packageEngines[id]; ok {
		return engine, true
	}
	if !r.allowFallback {
		return nil, false
	}
	engine, ok := r.engines[id]
	return engine, ok
}

func (r *ContainerEngineRegistry) SetPackageFallback(enabled bool) {
	if r == nil {
		return
	}
	r.allowFallback = enabled
}

func (r *ContainerEngineRegistry) SetPackageEngine(engine ContainerEngine) {
	if r == nil || engine == nil {
		return
	}
	if r.packageEngines == nil {
		r.packageEngines = map[EngineID]ContainerEngine{}
	}
	r.packageEngines[engine.ID()] = engine
}

func (r *ContainerEngineRegistry) ClearPackageEngines() {
	if r == nil {
		return
	}
	r.packageEngines = map[EngineID]ContainerEngine{}
}
