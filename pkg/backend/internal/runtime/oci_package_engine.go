package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	packageprotocol "github.com/xallet/xallet/protocol"
	ociProtocol "github.com/xallet/xallet/protocol/oci"
	pluginprotocol "github.com/xallet/xallet/protocol/plugin"
	secretdelivery "github.com/xallet/xallet/protocol/secretdelivery"
)

const registryPasswordEnvironmentKey = "XALLET_OCI_REGISTRY_PASSWORD"

// packageContainerEngine adapts the neutral OCI Manager Package contract to
// the XRI boundary consumed by Pocket reconciliation. It contains no engine
// command implementation; that code lives in the selected Package process.
type packageContainerEngine struct {
	plugin         PluginInvoker
	packageID      string
	id             EngineID
	secretDelivery secretDeliveryIssuer
}

// secretDeliveryIssuer is intentionally narrow: callers can issue an opaque
// one-time reference for a selected Package but cannot list, read, or persist
// arbitrary secret values.
type secretDeliveryIssuer interface {
	IssueEnvironment(packageID string, values map[string]string) ([]secretdelivery.Reference, error)
}

func newPackageContainerEngine(plugin PluginInvoker, packageID string, id EngineID, issuers ...secretDeliveryIssuer) ContainerEngine {
	if plugin == nil || strings.TrimSpace(packageID) == "" || id == "" {
		return nil
	}
	var issuer secretDeliveryIssuer
	if len(issuers) > 0 {
		issuer = issuers[0]
	}
	return &packageContainerEngine{plugin: plugin, packageID: packageID, id: id, secretDelivery: issuer}
}

func (e *packageContainerEngine) ID() EngineID { return e.id }

func (e *packageContainerEngine) XRICapabilities() []XRIOperation {
	return []XRIOperation{
		XRIOperationPull, XRIOperationBuild, XRIOperationCreate,
		XRIOperationStart, XRIOperationObserve, XRIOperationLogs,
		XRIOperationExec,
		XRIOperationStop, XRIOperationRemove,
	}
}

func (e *packageContainerEngine) Pull(ctx context.Context, image, platform string) error {
	request := ociProtocol.NewRequest("pull:"+string(e.id), string(e.id), ociProtocol.OperationPull)
	request.Image, request.Platform = image, platform
	_, err := e.invoke(ctx, pluginprotocol.OperationApply, request, nil)
	return err
}

func (e *packageContainerEngine) Build(ctx context.Context, image string, build ImageBuildSpec, platform string) error {
	request := ociProtocol.NewRequest("build:"+string(e.id), string(e.id), ociProtocol.OperationBuild)
	request.Image = image
	request.Build = &ociProtocol.BuildSpec{
		Context: build.Context, File: build.File, Target: build.Target,
		Args: cloneStringMap(build.Args), Platform: firstNonEmpty(platform, build.Platform),
	}
	_, err := e.invoke(ctx, pluginprotocol.OperationApply, request, nil)
	return err
}

func (e *packageContainerEngine) Create(ctx context.Context, spec InstanceSpec) (EngineInstance, error) {
	secretDeliveries, err := e.issueSecretDeliveries(spec.SensitiveEnvironment)
	if err != nil {
		return EngineInstance{}, err
	}
	request := ociProtocol.NewRequest("create:"+spec.Name, string(e.id), ociProtocol.OperationCreate)
	request.ContainerID = spec.ContainerID
	request.Instance = toOCIInstanceSpec(spec)
	request.SecretDeliveries = secretDeliveries
	response, err := e.invoke(ctx, pluginprotocol.OperationApply, request, nil)
	if err != nil {
		return EngineInstance{}, err
	}
	if response.Instance == nil || strings.TrimSpace(response.Instance.ID) == "" {
		return EngineInstance{}, fmt.Errorf("OCI Manager Package returned no Container identity")
	}
	engineID := EngineID(response.Instance.EngineID)
	if engineID == "" {
		engineID = e.id
	}
	return EngineInstance{ID: response.Instance.ID, EngineID: engineID, ContainerID: spec.ContainerID}, nil
}

func (e *packageContainerEngine) Start(ctx context.Context, instance EngineInstance) error {
	request := ociProtocol.NewRequest("start:"+instance.ID, string(e.id), ociProtocol.OperationStart)
	request.InstanceID, request.ContainerID = instance.ID, instance.ContainerID
	_, err := e.invoke(ctx, pluginprotocol.OperationApply, request, nil)
	return err
}

func (e *packageContainerEngine) Stop(ctx context.Context, instance EngineInstance, timeoutSeconds int) error {
	request := ociProtocol.NewRequest("stop:"+instance.ID, string(e.id), ociProtocol.OperationStop)
	request.InstanceID, request.ContainerID = instance.ID, instance.ContainerID
	request.Tail = timeoutSeconds
	_, err := e.invoke(ctx, pluginprotocol.OperationApply, request, nil)
	return err
}

func (e *packageContainerEngine) Remove(ctx context.Context, instance EngineInstance) error {
	request := ociProtocol.NewRequest("remove:"+instance.ID, string(e.id), ociProtocol.OperationRemove)
	request.InstanceID, request.ContainerID = instance.ID, instance.ContainerID
	_, err := e.invoke(ctx, pluginprotocol.OperationRemove, request, nil)
	return err
}

func (e *packageContainerEngine) Logs(ctx context.Context, instance EngineInstance, tail int) (string, error) {
	request := ociProtocol.NewRequest("logs:"+instance.ID, string(e.id), ociProtocol.OperationLogs)
	request.InstanceID, request.ContainerID, request.Tail = instance.ID, instance.ContainerID, tail
	response, err := e.invoke(ctx, pluginprotocol.OperationObserve, request, nil)
	if err != nil {
		return "", err
	}
	return response.Logs, nil
}

func (e *packageContainerEngine) Inspect(ctx context.Context, instance EngineInstance) (EngineInstanceState, error) {
	request := ociProtocol.NewRequest("inspect:"+instance.ID, string(e.id), ociProtocol.OperationInspect)
	request.InstanceID, request.ContainerID = instance.ID, instance.ContainerID
	response, err := e.invoke(ctx, pluginprotocol.OperationObserve, request, nil)
	if err != nil {
		return EngineInstanceState{}, err
	}
	if response.State == nil {
		return EngineInstanceState{}, fmt.Errorf("OCI Manager Package returned no Container state")
	}
	return EngineInstanceState{
		Exists: response.State.Exists, Running: response.State.Running,
		Status: response.State.Status, Healthy: response.State.Healthy,
		Health: response.State.Health,
	}, nil
}

func (e *packageContainerEngine) EnsureNetwork(ctx context.Context, name string, spec NetworkSpec) error {
	request := ociProtocol.NewRequest("ensure-network:"+name, string(e.id), ociProtocol.OperationEnsureNetwork)
	request.Name, request.NetworkSpec = name, toOCINetworkSpec(spec)
	_, err := e.invoke(ctx, pluginprotocol.OperationApply, request, nil)
	return err
}

func (e *packageContainerEngine) ConnectNetwork(ctx context.Context, instance EngineInstance, network string, aliases []string) error {
	request := ociProtocol.NewRequest("connect-network:"+instance.ID+":"+network, string(e.id), ociProtocol.OperationConnectNetwork)
	request.InstanceID, request.ContainerID, request.Network, request.Aliases = instance.ID, instance.ContainerID, network, append([]string(nil), aliases...)
	_, err := e.invoke(ctx, pluginprotocol.OperationApply, request, nil)
	return err
}

func (e *packageContainerEngine) RemoveNetwork(ctx context.Context, name string) error {
	request := ociProtocol.NewRequest("remove-network:"+name, string(e.id), ociProtocol.OperationRemoveNetwork)
	request.Name = name
	_, err := e.invoke(ctx, pluginprotocol.OperationRemove, request, nil)
	return err
}

func (e *packageContainerEngine) EnsureVolume(ctx context.Context, name string, labels map[string]string) error {
	request := ociProtocol.NewRequest("ensure-volume:"+name, string(e.id), ociProtocol.OperationEnsureVolume)
	request.Name, request.Labels = name, cloneStringMap(labels)
	_, err := e.invoke(ctx, pluginprotocol.OperationApply, request, nil)
	return err
}

func (e *packageContainerEngine) RemoveVolume(ctx context.Context, name string) error {
	request := ociProtocol.NewRequest("remove-volume:"+name, string(e.id), ociProtocol.OperationRemoveVolume)
	request.Name = name
	_, err := e.invoke(ctx, pluginprotocol.OperationRemove, request, nil)
	return err
}

func (e *packageContainerEngine) Exec(ctx context.Context, instance EngineInstance, command []string) (string, error) {
	request := ociProtocol.NewRequest("exec:"+instance.ID, string(e.id), ociProtocol.OperationExec)
	request.InstanceID, request.ContainerID, request.Args = instance.ID, instance.ContainerID, append([]string(nil), command...)
	response, err := e.invoke(ctx, pluginprotocol.OperationApply, request, nil)
	return response.Output, err
}

func (e *packageContainerEngine) Stats(ctx context.Context, instance EngineInstance) (map[string]string, error) {
	request := ociProtocol.NewRequest("stats:"+instance.ID, string(e.id), ociProtocol.OperationStats)
	request.InstanceID, request.ContainerID = instance.ID, instance.ContainerID
	response, err := e.invoke(ctx, pluginprotocol.OperationObserve, request, nil)
	return response.Stats, err
}

func (e *packageContainerEngine) Events(ctx context.Context, since, until string) (string, error) {
	request := ociProtocol.NewRequest("events:"+since+":"+until, string(e.id), ociProtocol.OperationEvents)
	request.Since, request.Until = since, until
	response, err := e.invoke(ctx, pluginprotocol.OperationObserve, request, nil)
	return response.Output, err
}

func (e *packageContainerEngine) PruneImages(ctx context.Context) (string, error) {
	request := ociProtocol.NewRequest("prune-images", string(e.id), ociProtocol.OperationPruneImages)
	response, err := e.invoke(ctx, pluginprotocol.OperationRemove, request, nil)
	return response.Output, err
}

func (e *packageContainerEngine) PruneVolumes(ctx context.Context) (string, error) {
	request := ociProtocol.NewRequest("prune-volumes", string(e.id), ociProtocol.OperationPruneVolumes)
	response, err := e.invoke(ctx, pluginprotocol.OperationRemove, request, nil)
	return response.Output, err
}

func (e *packageContainerEngine) Login(ctx context.Context, registry, username, password string) error {
	if strings.TrimSpace(registry) == "" || strings.TrimSpace(username) == "" || password == "" {
		return fmt.Errorf("registry, username, and password are required")
	}
	request := ociProtocol.NewRequest("login:"+registry+":"+username, string(e.id), ociProtocol.OperationLogin)
	request.Registry, request.Username, request.PasswordEnvironmentKey = registry, username, registryPasswordEnvironmentKey
	secretDeliveries, err := e.issueSecretDeliveries(map[string]string{registryPasswordEnvironmentKey: password})
	if err != nil {
		return err
	}
	request.SecretDeliveries = secretDeliveries
	_, err = e.invoke(ctx, pluginprotocol.OperationApply, request, nil)
	return err
}

func (e *packageContainerEngine) issueSecretDeliveries(values map[string]string) ([]secretdelivery.Reference, error) {
	if len(values) == 0 {
		return nil, nil
	}
	if e == nil || e.secretDelivery == nil {
		return nil, fmt.Errorf("OCI Manager Package does not support runtime secret delivery")
	}
	references, err := e.secretDelivery.IssueEnvironment(e.packageID, cloneStringMap(values))
	if err != nil {
		return nil, fmt.Errorf("issue OCI Manager secret delivery: %w", err)
	}
	if len(references) != len(values) {
		return nil, fmt.Errorf("OCI Manager secret delivery did not issue every secret reference")
	}
	return references, nil
}

func (e *packageContainerEngine) ListContainers(ctx context.Context) ([]string, error) {
	return e.list(ctx, ociProtocol.OperationListContainers)
}

func (e *packageContainerEngine) ListNetworks(ctx context.Context) ([]string, error) {
	return e.list(ctx, ociProtocol.OperationListNetworks)
}

func (e *packageContainerEngine) ListVolumes(ctx context.Context) ([]string, error) {
	return e.list(ctx, ociProtocol.OperationListVolumes)
}

func (e *packageContainerEngine) ListObservedContainers(ctx context.Context) ([]string, error) {
	return e.list(ctx, ociProtocol.OperationListObservedContainers)
}

func (e *packageContainerEngine) ListObservedNetworks(ctx context.Context) ([]string, error) {
	return e.list(ctx, ociProtocol.OperationListObservedNetworks)
}

func (e *packageContainerEngine) ListObservedVolumes(ctx context.Context) ([]string, error) {
	return e.list(ctx, ociProtocol.OperationListObservedVolumes)
}

func (e *packageContainerEngine) ListPocketContainers(ctx context.Context, applicationID string) ([]string, error) {
	request := ociProtocol.NewRequest("list-pocket-containers:"+applicationID, string(e.id), ociProtocol.OperationListPocketContainers)
	request.FilterApplicationID = applicationID
	response, err := e.invoke(ctx, pluginprotocol.OperationObserve, request, nil)
	return response.Items, err
}

func (e *packageContainerEngine) list(ctx context.Context, operation ociProtocol.Operation) ([]string, error) {
	request := ociProtocol.NewRequest("list:"+string(operation), string(e.id), operation)
	response, err := e.invoke(ctx, pluginprotocol.OperationObserve, request, nil)
	return response.Items, err
}

func (e *packageContainerEngine) invoke(ctx context.Context, operation string, request ociProtocol.Request, secretEnvironment map[string]string) (ociProtocol.Response, error) {
	payload, err := json.Marshal(request)
	if err != nil {
		return ociProtocol.Response{}, fmt.Errorf("encode OCI Manager request: %w", err)
	}
	invocation := PluginInvocation{
		Operation:         operation,
		Kind:              pluginprotocol.KindManager,
		PackageID:         e.packageID,
		Load:              Manifest{ID: "oci-manager:" + request.RequestID},
		Driver:            &Driver{Provider: string(e.id), Component: "oci-manager"},
		ContainerID:       request.ContainerID,
		SecretEnvironment: cloneStringMap(secretEnvironment),
		Intent:            payload,
	}
	if len(request.SecretDeliveries) > 0 {
		invocation.SecretRefs = []packageprotocol.SecretReference{{
			Name: secretdelivery.ReferenceName, Capability: secretdelivery.Capability,
		}}
	}
	invocation, err = admitPackageInvocation(invocation, e.plugin, packageprotocol.RoleManager)
	if err != nil {
		return ociProtocol.Response{}, err
	}
	result, err := e.plugin.Invoke(ctx, invocation)
	if err != nil {
		return ociProtocol.Response{}, err
	}
	if len(result.Payload) == 0 {
		return ociProtocol.Response{}, fmt.Errorf("OCI Manager Package returned an empty response")
	}
	var response ociProtocol.Response
	if err := json.Unmarshal(result.Payload, &response); err != nil {
		return ociProtocol.Response{}, fmt.Errorf("decode OCI Manager response: %w", err)
	}
	if response.Protocol != ociProtocol.Version || response.RequestID != request.RequestID {
		return ociProtocol.Response{}, fmt.Errorf("OCI Manager response identity does not match request")
	}
	if !response.OK {
		return response, fmt.Errorf("OCI Manager Package failed: %s", firstNonEmpty(response.Error, "operation failed"))
	}
	return response, nil
}

func toOCIInstanceSpec(spec InstanceSpec) *ociProtocol.InstanceSpec {
	secretKeys := make([]string, 0, len(spec.SensitiveEnvironment))
	for key := range spec.SensitiveEnvironment {
		secretKeys = append(secretKeys, key)
	}
	sort.Strings(secretKeys)
	endpoints := make(map[string]ociProtocol.EndpointSpec, len(spec.Endpoints))
	for key, value := range spec.Endpoints {
		endpoints[key] = ociProtocol.EndpointSpec{Capability: value.Capability, Target: value.Target, Published: value.Published, Protocol: value.Protocol, Visibility: value.Visibility}
	}
	volumes := make([]ociProtocol.VolumeSpec, 0, len(spec.Volumes))
	for _, value := range spec.Volumes {
		volumes = append(volumes, ociProtocol.VolumeSpec{Source: value.Source, Target: value.Target, Type: value.Type, ReadOnly: value.ReadOnly, Lifecycle: value.Lifecycle})
	}
	devices := make([]ociProtocol.DeviceSpec, 0, len(spec.Devices))
	for _, value := range spec.Devices {
		devices = append(devices, ociProtocol.DeviceSpec{Source: value.Source, Target: value.Target, Permissions: value.Permissions})
	}
	var health *ociProtocol.HealthSpec
	if spec.Health != nil {
		health = &ociProtocol.HealthSpec{Command: append([]string(nil), spec.Health.Command...), IntervalSeconds: spec.Health.IntervalSeconds, TimeoutSeconds: spec.Health.TimeoutSeconds, Retries: spec.Health.Retries, StartPeriodSeconds: spec.Health.StartPeriodSeconds}
	}
	return &ociProtocol.InstanceSpec{
		Name: spec.Name, ApplicationID: spec.ApplicationID, ServiceID: spec.ServiceID,
		Image: spec.Image, Platform: spec.Platform, Command: append([]string(nil), spec.Command...),
		Environment: cloneStringMap(spec.Environment), SecretEnvironmentKeys: secretKeys,
		ExtraHosts: cloneStringMap(spec.ExtraHosts), Endpoints: endpoints, Volumes: volumes,
		Networks: append([]string(nil), spec.Networks...), NetworkAliases: append([]string(nil), spec.NetworkAliases...),
		Resources: ociProtocol.ResourceSpec{CPUs: spec.Resources.CPUs, Memory: spec.Resources.Memory, PIDsLimit: spec.Resources.PIDsLimit, GPUs: append([]string(nil), spec.Resources.GPUs...)},
		Devices:   devices, Health: health, User: spec.User, WorkingDir: spec.WorkingDir,
		ReadOnly: spec.ReadOnly, Init: spec.Init, Privileged: spec.Privileged,
		CapAdd: append([]string(nil), spec.CapAdd...), SecurityOpt: append([]string(nil), spec.SecurityOpt...), RunArgs: append([]string(nil), spec.RunArgs...),
	}
}

func toOCINetworkSpec(spec NetworkSpec) *ociProtocol.NetworkSpec {
	return &ociProtocol.NetworkSpec{Driver: spec.Driver, Internal: spec.Internal, Scope: spec.Scope, Labels: cloneStringMap(spec.Labels)}
}
