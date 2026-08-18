package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

type InstanceSpec struct {
	Name                 string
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
	ID       string
	EngineID EngineID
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

// ContainerNetworkManager is the compatibility name for an engine's XNI
// implementation.
type ContainerNetworkManager interface {
	XNI
}

// XSI is the storage attachment boundary. The logical volume record and
// lifecycle policy live in Xallet; this provider owns native volume creation
// and deletion.
type XSI interface {
	EnsureVolume(context.Context, string, map[string]string) error
	RemoveVolume(context.Context, string) error
}

// ContainerVolumeManager is the compatibility name for an engine's XSI
// implementation.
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
// co.xallet.managed=true) so the runtime can discover resources that are no
// longer referenced by any persisted application record.
type ContainerResourceLister interface {
	ListContainers(context.Context) ([]string, error)
	ListNetworks(context.Context) ([]string, error)
	ListVolumes(context.Context) ([]string, error)
}

// ContainerObserver lists every container an engine can safely observe. It is
// deliberately separate from ContainerResourceLister: observing an external
// container never makes it Xallet-managed or eligible for lifecycle control.
// Returned engine-native IDs are transformed before entering Computer
// inventory.
type ContainerObserver interface {
	ListObservedContainers(context.Context) ([]string, error)
}

// ContainerNetworkObserver and ContainerVolumeObserver enumerate all visible
// OCI resources for Computer monitoring. Like ContainerObserver, they confer
// no lifecycle authority over resources that are not explicitly Xallet-owned.
type ContainerNetworkObserver interface {
	ListObservedNetworks(context.Context) ([]string, error)
}

type ContainerVolumeObserver interface {
	ListObservedVolumes(context.Context) ([]string, error)
}

// PocketContainerLister lists containers belonging to a specific Xallet
// Pocket (labelled co.xallet.application=<id>). Engines that implement
// this let the controller sweep residual containers that hold ports or leave
// the engine in a bad state before starting a load.
type PocketContainerLister interface {
	ListPocketContainers(context.Context, string) ([]string, error)
}

type CLIContainerEngine struct {
	id     EngineID
	runner ProbeCommandRunner
}

func NewCLIContainerEngine(id EngineID, runner ProbeCommandRunner) *CLIContainerEngine {
	if runner == nil {
		runner = ExecProbeCommandRunner{}
	}
	return &CLIContainerEngine{id: id, runner: runner}
}

func (e *CLIContainerEngine) ID() EngineID { return e.id }

func (e *CLIContainerEngine) XRICapabilities() []XRIOperation {
	return []XRIOperation{
		XRIOperationPull, XRIOperationBuild, XRIOperationCreate,
		XRIOperationStart, XRIOperationObserve, XRIOperationLogs,
		XRIOperationStop, XRIOperationRemove,
	}
}

func (e *CLIContainerEngine) Pull(ctx context.Context, image, platform string) error {
	var name string
	var args []string
	switch e.id {
	case EngineDocker, EnginePodman:
		name = string(e.id)
		args = []string{"pull"}
		if platform != "" {
			args = append(args, "--platform", platform)
		}
		args = append(args, image)
	case EngineAppleContainer:
		name = "container"
		args = []string{"image", "pull", "--progress", "plain"}
		if platform != "" {
			args = append(args, "--platform", platform)
		}
		args = append(args, image)
	default:
		return fmt.Errorf("unsupported container engine %s", e.id)
	}
	output, err := e.runner.Run(ctx, name, args...)
	if err != nil {
		return engineCommandError(e.id, "pull", output, err)
	}
	return nil
}

func (e *CLIContainerEngine) Build(ctx context.Context, image string, build ImageBuildSpec, platform string) error {
	name := e.binary()
	args := []string{"build", "--tag", image, "--label", "co.xallet.managed=true"}
	if build.File != "" {
		args = append(args, "--file", build.File)
	}
	if platform != "" {
		args = append(args, "--platform", platform)
	}
	args = append(args, build.Context)
	output, err := e.runner.Run(ctx, name, args...)
	if err != nil {
		return engineCommandError(e.id, "build", output, err)
	}
	return nil
}

func (e *CLIContainerEngine) Create(ctx context.Context, spec InstanceSpec) (EngineInstance, error) {
	name, args, err := e.createCommand(spec)
	if err != nil {
		return EngineInstance{}, err
	}
	var output []byte
	if len(spec.SensitiveEnvironment) > 0 {
		environmentRunner, ok := e.runner.(EnvironmentProbeCommandRunner)
		if !ok {
			return EngineInstance{}, fmt.Errorf("%s command runner does not support secret environment injection", e.id)
		}
		output, err = environmentRunner.RunEnvironment(ctx, spec.SensitiveEnvironment, name, args...)
	} else {
		output, err = e.runner.Run(ctx, name, args...)
	}
	if err != nil {
		return EngineInstance{}, engineCommandError(e.id, "create", output, err)
	}
	return EngineInstance{ID: createdContainerNativeID(e.id, output, spec.Name), EngineID: e.id}, nil
}

// createdContainerNativeID preserves the OCI engine's durable instance ID
// when Docker or Podman returns one. Xallet still assigns spec.Name for human
// readable naming, but inventory and persisted Pocket state must use the same
// native identity returned by `ps -q` so managed observations remain exact.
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

func (e *CLIContainerEngine) Start(ctx context.Context, instance EngineInstance) error {
	name := e.binary()
	output, err := e.runner.Run(ctx, name, "start", instance.ID)
	if err != nil {
		return engineCommandError(e.id, "start", output, err)
	}
	return nil
}

func (e *CLIContainerEngine) Stop(ctx context.Context, instance EngineInstance, timeoutSeconds int) error {
	if timeoutSeconds <= 0 {
		timeoutSeconds = 10
	}
	name := e.binary()
	args := []string{"stop"}
	switch e.id {
	case EngineDocker, EnginePodman:
		args = append(args, "--time", strconv.Itoa(timeoutSeconds), instance.ID)
	case EngineAppleContainer:
		args = append(args, "--time", strconv.Itoa(timeoutSeconds), instance.ID)
	default:
		return fmt.Errorf("unsupported container engine %s", e.id)
	}
	output, err := e.runner.Run(ctx, name, args...)
	if err != nil {
		return engineCommandError(e.id, "stop", output, err)
	}
	return nil
}

func (e *CLIContainerEngine) Remove(ctx context.Context, instance EngineInstance) error {
	name := e.binary()
	command := "rm"
	if e.id == EngineAppleContainer {
		command = "delete"
	}
	output, err := e.runner.Run(ctx, name, command, instance.ID)
	if err != nil {
		return engineCommandError(e.id, "remove", output, err)
	}
	return nil
}

func (e *CLIContainerEngine) Logs(ctx context.Context, instance EngineInstance, tail int) (string, error) {
	if tail <= 0 {
		tail = 200
	}
	name := e.binary()
	args := []string{"logs"}
	if e.id == EngineAppleContainer {
		args = append(args, "-n", strconv.Itoa(tail), instance.ID)
	} else {
		args = append(args, "--tail", strconv.Itoa(tail), instance.ID)
	}
	output, err := e.runner.Run(ctx, name, args...)
	if err != nil {
		return "", engineCommandError(e.id, "logs", output, err)
	}
	return string(output), nil
}

func (e *CLIContainerEngine) Inspect(ctx context.Context, instance EngineInstance) (EngineInstanceState, error) {
	name := e.binary()
	var args []string
	switch e.id {
	case EngineDocker:
		args = []string{"inspect", "--format", "{{json .State}}", instance.ID}
	case EnginePodman:
		args = []string{"inspect", "--format", "json", instance.ID}
	case EngineAppleContainer:
		args = []string{"inspect", instance.ID}
	default:
		return EngineInstanceState{}, fmt.Errorf("unsupported container engine %s", e.id)
	}
	output, err := e.runner.Run(ctx, name, args...)
	if err != nil {
		message := strings.ToLower(string(output))
		if strings.Contains(message, "no such") || strings.Contains(message, "not found") {
			return EngineInstanceState{Exists: false, Status: "missing"}, nil
		}
		return EngineInstanceState{}, engineCommandError(e.id, "inspect", output, err)
	}
	text := strings.ToLower(string(output))
	compact := strings.NewReplacer(" ", "", "\n", "", "\r", "", "\t", "").Replace(text)
	running := strings.Contains(compact, `"running":true`) ||
		strings.Contains(compact, `"status":"running"`) ||
		strings.Contains(compact, `"state":"running"`)
	status := "stopped"
	if running {
		status = "running"
	}
	health := ""
	healthy := false
	switch {
	case strings.Contains(compact, `"health":{"status":"healthy"`),
		strings.Contains(compact, `"healthcheck":{"status":"healthy"`):
		health, healthy = "healthy", true
	case strings.Contains(compact, `"health":{"status":"starting"`),
		strings.Contains(compact, `"healthcheck":{"status":"starting"`):
		health = "starting"
	case strings.Contains(compact, `"health":{"status":"unhealthy"`),
		strings.Contains(compact, `"healthcheck":{"status":"unhealthy"`):
		health = "unhealthy"
	}
	return EngineInstanceState{
		Exists:  true,
		Running: running,
		Status:  status,
		Healthy: healthy,
		Health:  health,
	}, nil
}

func (e *CLIContainerEngine) EnsureNetwork(ctx context.Context, name string, spec NetworkSpec) error {
	if e.id == EngineAppleContainer {
		return fmt.Errorf("%s custom network management is not supported", e.id)
	}
	if output, err := e.runner.Run(ctx, e.binary(), "network", "inspect", name); err == nil {
		return nil
	} else if !strings.Contains(strings.ToLower(string(output)), "not found") &&
		!strings.Contains(strings.ToLower(string(output)), "no such") {
		return engineCommandError(e.id, "inspect network", output, err)
	}
	args := []string{"network", "create", "--label", "co.xallet.managed=true"}
	if spec.Driver != "" {
		args = append(args, "--driver", spec.Driver)
	}
	if spec.Internal {
		args = append(args, "--internal")
	}
	keys := make([]string, 0, len(spec.Labels))
	for key := range spec.Labels {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		args = append(args, "--label", key+"="+spec.Labels[key])
	}
	args = append(args, name)
	output, err := e.runner.Run(ctx, e.binary(), args...)
	if err != nil {
		return engineCommandError(e.id, "create network", output, err)
	}
	return nil
}

func (e *CLIContainerEngine) ConnectNetwork(
	ctx context.Context,
	instance EngineInstance,
	network string,
	aliases []string,
) error {
	if e.id == EngineAppleContainer {
		return fmt.Errorf("%s custom network management is not supported", e.id)
	}
	args := []string{"network", "connect"}
	for _, alias := range aliases {
		args = append(args, "--alias", alias)
	}
	args = append(args, network, instance.ID)
	output, err := e.runner.Run(ctx, e.binary(), args...)
	if err != nil {
		return engineCommandError(e.id, "connect network", output, err)
	}
	return nil
}

func (e *CLIContainerEngine) RemoveNetwork(ctx context.Context, name string) error {
	if e.id == EngineAppleContainer {
		return nil
	}
	output, err := e.runner.Run(ctx, e.binary(), "network", "rm", name)
	if err != nil {
		text := strings.ToLower(string(output))
		if strings.Contains(text, "not found") || strings.Contains(text, "no such") {
			return nil
		}
		return engineCommandError(e.id, "remove network", output, err)
	}
	return nil
}

func (e *CLIContainerEngine) EnsureVolume(ctx context.Context, name string, labels map[string]string) error {
	if output, err := e.runner.Run(ctx, e.binary(), "volume", "inspect", name); err == nil {
		return nil
	} else if !strings.Contains(strings.ToLower(string(output)), "not found") &&
		!strings.Contains(strings.ToLower(string(output)), "no such") {
		return engineCommandError(e.id, "inspect volume", output, err)
	}
	args := []string{"volume", "create", "--label", "co.xallet.managed=true"}
	keys := make([]string, 0, len(labels))
	for key := range labels {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		args = append(args, "--label", key+"="+labels[key])
	}
	args = append(args, name)
	output, err := e.runner.Run(ctx, e.binary(), args...)
	if err != nil {
		return engineCommandError(e.id, "create volume", output, err)
	}
	return nil
}

func (e *CLIContainerEngine) RemoveVolume(ctx context.Context, name string) error {
	output, err := e.runner.Run(ctx, e.binary(), "volume", "rm", name)
	if err != nil {
		text := strings.ToLower(string(output))
		if strings.Contains(text, "not found") || strings.Contains(text, "no such") {
			return nil
		}
		return engineCommandError(e.id, "remove volume", output, err)
	}
	return nil
}

func (e *CLIContainerEngine) Exec(ctx context.Context, instance EngineInstance, command []string) (string, error) {
	if len(command) == 0 {
		return "", errors.New("exec command is required")
	}
	args := append([]string{"exec", instance.ID}, command...)
	output, err := e.runner.Run(ctx, e.binary(), args...)
	if err != nil {
		return "", engineCommandError(e.id, "exec", output, err)
	}
	return string(output), nil
}

func (e *CLIContainerEngine) Login(ctx context.Context, registry, username, password string) error {
	if strings.TrimSpace(registry) == "" || strings.TrimSpace(username) == "" || password == "" {
		return errors.New("registry, username, and password are required")
	}
	runner, ok := e.runner.(InputProbeCommandRunner)
	if !ok {
		return fmt.Errorf("%s command runner does not support password input", e.id)
	}
	output, err := runner.RunInput(
		ctx,
		[]byte(password),
		e.binary(),
		"login",
		"--username",
		username,
		"--password-stdin",
		registry,
	)
	if err != nil {
		return engineCommandError(e.id, "registry login", output, err)
	}
	return nil
}

func (e *CLIContainerEngine) Stats(ctx context.Context, instance EngineInstance) (map[string]string, error) {
	if e.id == EngineAppleContainer {
		return nil, fmt.Errorf("%s stats are not supported", e.id)
	}
	format := `{{json .}}`
	output, err := e.runner.Run(ctx, e.binary(), "stats", "--no-stream", "--format", format, instance.ID)
	if err != nil {
		return nil, engineCommandError(e.id, "stats", output, err)
	}
	values := map[string]string{}
	if err := json.Unmarshal(bytes.TrimSpace(output), &values); err != nil {
		return nil, fmt.Errorf("decode %s stats: %w", e.id, err)
	}
	return values, nil
}

func (e *CLIContainerEngine) Events(ctx context.Context, since, until string) (string, error) {
	if e.id == EngineAppleContainer {
		return "", fmt.Errorf("%s events are not supported", e.id)
	}
	args := []string{"events", "--filter", "label=co.xallet.managed=true"}
	if since != "" {
		args = append(args, "--since", since)
	}
	if until != "" {
		args = append(args, "--until", until)
	}
	output, err := e.runner.Run(ctx, e.binary(), args...)
	if err != nil {
		return "", engineCommandError(e.id, "events", output, err)
	}
	return string(output), nil
}

func (e *CLIContainerEngine) PruneImages(ctx context.Context) (string, error) {
	output, err := e.runner.Run(ctx, e.binary(), "image", "prune", "--force", "--filter", "label=co.xallet.managed=true")
	if err != nil {
		return "", engineCommandError(e.id, "prune images", output, err)
	}
	return string(output), nil
}

func (e *CLIContainerEngine) PruneVolumes(ctx context.Context) (string, error) {
	if e.id == EngineAppleContainer {
		return "", fmt.Errorf("%s volume pruning is not supported", e.id)
	}
	output, err := e.runner.Run(ctx, e.binary(), "volume", "prune", "--force", "--filter", "label=co.xallet.managed=true")
	if err != nil {
		return "", engineCommandError(e.id, "prune volumes", output, err)
	}
	return string(output), nil
}

func (e *CLIContainerEngine) ListContainers(ctx context.Context) ([]string, error) {
	if e.id == EngineAppleContainer {
		return nil, fmt.Errorf("%s container listing is not supported", e.id)
	}
	output, err := e.runner.Run(
		ctx, e.binary(), "ps", "-a", "-q", "--no-trunc", "--filter", "label=co.xallet.managed=true",
	)
	if err != nil {
		return nil, engineCommandError(e.id, "list containers", output, err)
	}
	return splitListOutput(output), nil
}

func (e *CLIContainerEngine) ListObservedContainers(ctx context.Context) ([]string, error) {
	if e.id == EngineAppleContainer {
		return nil, fmt.Errorf("%s container listing is not supported", e.id)
	}
	output, err := e.runner.Run(ctx, e.binary(), "ps", "-a", "-q", "--no-trunc")
	if err != nil {
		return nil, engineCommandError(e.id, "observe containers", output, err)
	}
	return splitListOutput(output), nil
}

func (e *CLIContainerEngine) ListObservedNetworks(ctx context.Context) ([]string, error) {
	if e.id == EngineAppleContainer {
		return nil, fmt.Errorf("%s network listing is not supported", e.id)
	}
	output, err := e.runner.Run(ctx, e.binary(), "network", "ls", "-q", "--no-trunc")
	if err != nil {
		return nil, engineCommandError(e.id, "observe networks", output, err)
	}
	return splitListOutput(output), nil
}

func (e *CLIContainerEngine) ListObservedVolumes(ctx context.Context) ([]string, error) {
	if e.id == EngineAppleContainer {
		return nil, fmt.Errorf("%s volume listing is not supported", e.id)
	}
	output, err := e.runner.Run(ctx, e.binary(), "volume", "ls", "-q")
	if err != nil {
		return nil, engineCommandError(e.id, "observe volumes", output, err)
	}
	return splitListOutput(output), nil
}

func (e *CLIContainerEngine) ListPocketContainers(ctx context.Context, applicationID string) ([]string, error) {
	if e.id == EngineAppleContainer {
		return nil, nil
	}
	output, err := e.runner.Run(
		ctx, e.binary(), "ps", "-a", "-q", "--no-trunc",
		"--filter", "label=co.xallet.managed=true",
		"--filter", "label=co.xallet.application="+applicationID,
	)
	if err != nil {
		return nil, engineCommandError(e.id, "list application containers", output, err)
	}
	return splitListOutput(output), nil
}

func (e *CLIContainerEngine) ListNetworks(ctx context.Context) ([]string, error) {
	if e.id == EngineAppleContainer {
		return nil, nil
	}
	output, err := e.runner.Run(
		ctx, e.binary(), "network", "ls", "-q", "--no-trunc", "--filter", "label=co.xallet.managed=true",
	)
	if err != nil {
		return nil, engineCommandError(e.id, "list networks", output, err)
	}
	return splitListOutput(output), nil
}

func (e *CLIContainerEngine) ListVolumes(ctx context.Context) ([]string, error) {
	if e.id == EngineAppleContainer {
		return nil, nil
	}
	output, err := e.runner.Run(
		ctx, e.binary(), "volume", "ls", "-q", "--filter", "label=co.xallet.managed=true",
	)
	if err != nil {
		return nil, engineCommandError(e.id, "list volumes", output, err)
	}
	return splitListOutput(output), nil
}

func splitListOutput(output []byte) []string {
	items := []string{}
	for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			items = append(items, line)
		}
	}
	return items
}

func (e *CLIContainerEngine) binary() string {
	if e.id == EngineAppleContainer {
		return "container"
	}
	return string(e.id)
}

func (e *CLIContainerEngine) createCommand(spec InstanceSpec) (string, []string, error) {
	if strings.TrimSpace(spec.Name) == "" || strings.TrimSpace(spec.Image) == "" {
		return "", nil, fmt.Errorf("container name and image are required")
	}
	name := e.binary()
	args := []string{"create", "--name", spec.Name}
	labels := []string{
		"co.xallet.application=" + spec.ApplicationID,
		"co.xallet.managed=true",
		"co.xallet.service=" + spec.ServiceID,
	}
	for _, label := range labels {
		args = append(args, "--label", label)
	}
	if spec.Platform != "" {
		args = append(args, "--platform", spec.Platform)
	}
	envKeys := make([]string, 0, len(spec.Environment))
	for key := range spec.Environment {
		envKeys = append(envKeys, key)
	}
	sort.Strings(envKeys)
	for _, key := range envKeys {
		args = append(args, "--env", key+"="+spec.Environment[key])
	}
	secretKeys := make([]string, 0, len(spec.SensitiveEnvironment))
	for key := range spec.SensitiveEnvironment {
		secretKeys = append(secretKeys, key)
	}
	sort.Strings(secretKeys)
	for _, key := range secretKeys {
		args = append(args, "--env", key)
	}
	hostnames := make([]string, 0, len(spec.ExtraHosts))
	for hostname := range spec.ExtraHosts {
		hostnames = append(hostnames, hostname)
	}
	sort.Strings(hostnames)
	for _, hostname := range hostnames {
		if e.id != EngineDocker && e.id != EnginePodman {
			return "", nil, fmt.Errorf("%s does not support Xallet .xt service host mappings", e.id)
		}
		args = append(args, "--add-host", hostname+":"+spec.ExtraHosts[hostname])
	}
	endpointNames := make([]string, 0, len(spec.Endpoints))
	for endpointName := range spec.Endpoints {
		endpointNames = append(endpointNames, endpointName)
	}
	sort.Strings(endpointNames)
	for _, endpointName := range endpointNames {
		endpoint := spec.Endpoints[endpointName]
		if endpoint.Published > 0 {
			publish := strconv.Itoa(endpoint.Published) + ":" + strconv.Itoa(endpoint.Target)
			if endpoint.Visibility == "private" {
				publish = "127.0.0.1:" + publish
			}
			if endpoint.Protocol == "udp" {
				publish += "/udp"
			}
			args = append(args, "--publish", publish)
		}
	}
	volumes := append([]VolumeSpec(nil), spec.Volumes...)
	sort.Slice(volumes, func(i, j int) bool { return volumes[i].Target < volumes[j].Target })
	for _, volume := range volumes {
		mount := volume.Source + ":" + volume.Target
		if volume.ReadOnly {
			mount += ":ro"
		}
		args = append(args, "--volume", mount)
	}
	if len(spec.Networks) > 0 {
		args = append(args, "--network", spec.Networks[0])
		for _, alias := range spec.NetworkAliases {
			args = append(args, "--network-alias", alias)
		}
	}
	if spec.Resources.CPUs != "" {
		args = append(args, "--cpus", spec.Resources.CPUs)
	}
	if spec.Resources.Memory != "" {
		args = append(args, "--memory", spec.Resources.Memory)
	}
	if spec.Resources.PIDsLimit > 0 {
		args = append(args, "--pids-limit", strconv.Itoa(spec.Resources.PIDsLimit))
	}
	if len(spec.Resources.GPUs) > 0 {
		if e.id != EngineDocker {
			return "", nil, fmt.Errorf("%s does not support Xallet GPU assignments", e.id)
		}
		args = append(args, "--gpus", strings.Join(spec.Resources.GPUs, ","))
	}
	for _, device := range spec.Devices {
		if e.id == EngineAppleContainer {
			return "", nil, fmt.Errorf("%s does not support Xallet device assignments", e.id)
		}
		value := device.Source
		if device.Target != "" {
			value += ":" + device.Target
		}
		if device.Permissions != "" {
			value += ":" + device.Permissions
		}
		args = append(args, "--device", value)
	}
	if spec.Health != nil {
		args = append(args, "--health-cmd", strings.Join(spec.Health.Command, " "))
		if spec.Health.IntervalSeconds > 0 {
			args = append(args, "--health-interval", strconv.Itoa(spec.Health.IntervalSeconds)+"s")
		}
		if spec.Health.TimeoutSeconds > 0 {
			args = append(args, "--health-timeout", strconv.Itoa(spec.Health.TimeoutSeconds)+"s")
		}
		if spec.Health.Retries > 0 {
			args = append(args, "--health-retries", strconv.Itoa(spec.Health.Retries))
		}
		if spec.Health.StartPeriodSeconds > 0 {
			args = append(args, "--health-start-period", strconv.Itoa(spec.Health.StartPeriodSeconds)+"s")
		}
	}
	if spec.User != "" {
		args = append(args, "--user", spec.User)
	}
	if spec.WorkingDir != "" {
		args = append(args, "--workdir", spec.WorkingDir)
	}
	if spec.ReadOnly {
		args = append(args, "--read-only")
	}
	if spec.Init {
		args = append(args, "--init")
	}
	if spec.Privileged {
		args = append(args, "--privileged")
	}
	for _, cap := range spec.CapAdd {
		args = append(args, "--cap-add", cap)
	}
	for _, opt := range spec.SecurityOpt {
		args = append(args, "--security-opt", opt)
	}
	args = append(args, spec.RunArgs...)
	args = append(args, spec.Image)
	args = append(args, spec.Command...)
	return name, args, nil
}

func engineCommandError(id EngineID, action string, output []byte, err error) error {
	message := strings.TrimSpace(string(output))
	if message == "" {
		return fmt.Errorf("%s %s: %w", id, action, err)
	}
	return fmt.Errorf("%s %s: %s: %w", id, action, message, err)
}

type ContainerEngineRegistry struct {
	engines map[EngineID]ContainerEngine
}

func NewContainerEngineRegistry(engines ...ContainerEngine) *ContainerEngineRegistry {
	if len(engines) == 0 {
		engines = []ContainerEngine{
			NewCLIContainerEngine(EngineDocker, nil),
			NewCLIContainerEngine(EnginePodman, nil),
			NewCLIContainerEngine(EngineAppleContainer, nil),
		}
	}
	registry := &ContainerEngineRegistry{engines: make(map[EngineID]ContainerEngine, len(engines))}
	for _, engine := range engines {
		registry.engines[engine.ID()] = engine
	}
	return registry
}

func (r *ContainerEngineRegistry) List() []ContainerEngine {
	ids := make([]EngineID, 0, len(r.engines))
	for id := range r.engines {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	engines := make([]ContainerEngine, 0, len(ids))
	for _, id := range ids {
		engines = append(engines, r.engines[id])
	}
	return engines
}

func (r *ContainerEngineRegistry) Get(id EngineID) (ContainerEngine, bool) {
	engine, ok := r.engines[id]
	return engine, ok
}
