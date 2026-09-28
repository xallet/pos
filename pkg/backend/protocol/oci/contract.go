// Package oci defines the provider-neutral lifecycle contract for a Manager
// Package that creates and supervises OCI-style Containers.
package oci

import (
	"fmt"
	"strings"
	"time"

	secretdelivery "github.com/xallet/xallet/protocol/secretdelivery"
)

const Version = "xallet.oci.v1"

type Operation string

const (
	OperationProbe                  Operation = "probe"
	OperationPull                   Operation = "pull"
	OperationBuild                  Operation = "build"
	OperationCreate                 Operation = "create"
	OperationStart                  Operation = "start"
	OperationStop                   Operation = "stop"
	OperationRemove                 Operation = "remove"
	OperationLogs                   Operation = "logs"
	OperationInspect                Operation = "inspect"
	OperationEnsureNetwork          Operation = "ensure-network"
	OperationConnectNetwork         Operation = "connect-network"
	OperationRemoveNetwork          Operation = "remove-network"
	OperationEnsureVolume           Operation = "ensure-volume"
	OperationRemoveVolume           Operation = "remove-volume"
	OperationExec                   Operation = "exec"
	OperationStats                  Operation = "stats"
	OperationEvents                 Operation = "events"
	OperationPruneImages            Operation = "prune-images"
	OperationPruneVolumes           Operation = "prune-volumes"
	OperationLogin                  Operation = "login"
	OperationListContainers         Operation = "list-containers"
	OperationListNetworks           Operation = "list-networks"
	OperationListVolumes            Operation = "list-volumes"
	OperationListObservedContainers Operation = "list-observed-containers"
	OperationListObservedNetworks   Operation = "list-observed-networks"
	OperationListObservedVolumes    Operation = "list-observed-volumes"
	OperationListPocketContainers   Operation = "list-pocket-containers"
)

type Request struct {
	Protocol  string    `json:"protocol"`
	RequestID string    `json:"requestId"`
	EngineID  string    `json:"engineId"`
	Operation Operation `json:"operation"`
	// ContainerID is the stable Xallet-owned Container identity. InstanceID
	// remains the Manager/provider-native identity and must not become the
	// public graph identity.
	ContainerID string            `json:"containerId,omitempty"`
	Image       string            `json:"image,omitempty"`
	Platform    string            `json:"platform,omitempty"`
	Build       *BuildSpec        `json:"build,omitempty"`
	Instance    *InstanceSpec     `json:"instance,omitempty"`
	InstanceID  string            `json:"instanceId,omitempty"`
	Tail        int               `json:"tail,omitempty"`
	Name        string            `json:"name,omitempty"`
	Network     string            `json:"network,omitempty"`
	NetworkSpec *NetworkSpec      `json:"networkSpec,omitempty"`
	Aliases     []string          `json:"aliases,omitempty"`
	Labels      map[string]string `json:"labels,omitempty"`
	Args        []string          `json:"args,omitempty"`
	Since       string            `json:"since,omitempty"`
	Until       string            `json:"until,omitempty"`
	Registry    string            `json:"registry,omitempty"`
	Username    string            `json:"username,omitempty"`
	// PasswordEnvironmentKey names a host-only environment variable. The
	// password itself is never part of this request.
	PasswordEnvironmentKey string `json:"passwordEnvironmentKey,omitempty"`
	// SecretDeliveries are opaque one-time references resolved through the
	// dedicated local secret-delivery transport. They contain no values and are
	// intentionally separate from normal Package request data.
	SecretDeliveries    []secretdelivery.Reference `json:"secretDeliveries,omitempty"`
	FilterApplicationID string                     `json:"filterApplicationId,omitempty"`
}

type BuildSpec struct {
	Context  string            `json:"context"`
	File     string            `json:"file,omitempty"`
	Target   string            `json:"target,omitempty"`
	Args     map[string]string `json:"args,omitempty"`
	Platform string            `json:"platform,omitempty"`
}

type NetworkSpec struct {
	Driver   string            `json:"driver,omitempty"`
	Internal bool              `json:"internal,omitempty"`
	Scope    string            `json:"scope,omitempty"`
	Labels   map[string]string `json:"labels,omitempty"`
}

// InstanceSpec deliberately carries only secret environment names. Values
// remain in the Manager Package process environment or arrive through the
// dedicated one-time secret-delivery transport; they never cross this protocol
// boundary.
type InstanceSpec struct {
	Name                  string                  `json:"name"`
	ApplicationID         string                  `json:"applicationId,omitempty"`
	ServiceID             string                  `json:"serviceId,omitempty"`
	Image                 string                  `json:"image"`
	Platform              string                  `json:"platform,omitempty"`
	Command               []string                `json:"command,omitempty"`
	Environment           map[string]string       `json:"environment,omitempty"`
	SecretEnvironmentKeys []string                `json:"secretEnvironmentKeys,omitempty"`
	ExtraHosts            map[string]string       `json:"extraHosts,omitempty"`
	Endpoints             map[string]EndpointSpec `json:"endpoints,omitempty"`
	Volumes               []VolumeSpec            `json:"volumes,omitempty"`
	Networks              []string                `json:"networks,omitempty"`
	NetworkAliases        []string                `json:"networkAliases,omitempty"`
	Resources             ResourceSpec            `json:"resources,omitempty"`
	Devices               []DeviceSpec            `json:"devices,omitempty"`
	Health                *HealthSpec             `json:"health,omitempty"`
	User                  string                  `json:"user,omitempty"`
	WorkingDir            string                  `json:"workingDir,omitempty"`
	ReadOnly              bool                    `json:"readOnly,omitempty"`
	Init                  bool                    `json:"init,omitempty"`
	Privileged            bool                    `json:"privileged,omitempty"`
	CapAdd                []string                `json:"capAdd,omitempty"`
	SecurityOpt           []string                `json:"securityOpt,omitempty"`
	RunArgs               []string                `json:"runArgs,omitempty"`
}

type EndpointSpec struct {
	Capability string `json:"capability,omitempty"`
	Target     int    `json:"target"`
	Published  int    `json:"published,omitempty"`
	Protocol   string `json:"protocol"`
	Visibility string `json:"visibility,omitempty"`
}

type VolumeSpec struct {
	Source    string `json:"source"`
	Target    string `json:"target"`
	Type      string `json:"type,omitempty"`
	ReadOnly  bool   `json:"readOnly,omitempty"`
	Lifecycle string `json:"lifecycle,omitempty"`
}

type ResourceSpec struct {
	CPUs      string   `json:"cpus,omitempty"`
	Memory    string   `json:"memory,omitempty"`
	PIDsLimit int      `json:"pidsLimit,omitempty"`
	GPUs      []string `json:"gpus,omitempty"`
}

type DeviceSpec struct {
	Source      string `json:"source"`
	Target      string `json:"target,omitempty"`
	Permissions string `json:"permissions,omitempty"`
}

type HealthSpec struct {
	Command            []string `json:"command"`
	IntervalSeconds    int      `json:"intervalSeconds,omitempty"`
	TimeoutSeconds     int      `json:"timeoutSeconds,omitempty"`
	Retries            int      `json:"retries,omitempty"`
	StartPeriodSeconds int      `json:"startPeriodSeconds,omitempty"`
}

type EngineInstance struct {
	ID       string `json:"id"`
	EngineID string `json:"engineId"`
}

type InstanceState struct {
	Exists  bool   `json:"exists"`
	Running bool   `json:"running"`
	Status  string `json:"status,omitempty"`
	Healthy bool   `json:"healthy"`
	Health  string `json:"health,omitempty"`
}

type Response struct {
	Protocol  string             `json:"protocol"`
	RequestID string             `json:"requestId"`
	OK        bool               `json:"ok"`
	Error     string             `json:"error,omitempty"`
	Instance  *EngineInstance    `json:"instance,omitempty"`
	State     *InstanceState     `json:"state,omitempty"`
	Logs      string             `json:"logs,omitempty"`
	Output    string             `json:"output,omitempty"`
	Stats     map[string]string  `json:"stats,omitempty"`
	Items     []string           `json:"items,omitempty"`
	Engine    *EngineObservation `json:"engine,omitempty"`
}

// EngineObservation is the typed, privacy-safe projection of one OCI engine.
// The Manager Package owns command discovery and parsing; xalletd only
// receives normalized health and capability facts.
type EngineObservation struct {
	EngineID     string    `json:"engineId"`
	Available    bool      `json:"available"`
	Health       string    `json:"health,omitempty"`
	Version      string    `json:"version,omitempty"`
	Platform     string    `json:"platform,omitempty"`
	Rootless     bool      `json:"rootless,omitempty"`
	Interfaces   []string  `json:"interfaces,omitempty"`
	Capabilities []string  `json:"capabilities"`
	Limitations  []string  `json:"limitations,omitempty"`
	Error        string    `json:"error,omitempty"`
	ObservedAt   time.Time `json:"observedAt"`
}

func NewRequest(requestID, engineID string, operation Operation) Request {
	return Request{Protocol: Version, RequestID: strings.TrimSpace(requestID), EngineID: strings.TrimSpace(engineID), Operation: operation}
}

func (request Request) Validate() error {
	if request.Protocol != Version {
		return fmt.Errorf("unsupported OCI protocol %q", request.Protocol)
	}
	if strings.TrimSpace(request.RequestID) == "" {
		return fmt.Errorf("OCI request id is required")
	}
	if strings.TrimSpace(request.EngineID) == "" {
		return fmt.Errorf("OCI engine id is required")
	}
	switch request.Operation {
	case OperationProbe, OperationPull, OperationBuild, OperationCreate, OperationStart,
		OperationStop, OperationRemove, OperationLogs, OperationInspect,
		OperationEnsureNetwork, OperationConnectNetwork, OperationRemoveNetwork,
		OperationEnsureVolume, OperationRemoveVolume, OperationExec, OperationStats,
		OperationEvents, OperationPruneImages, OperationPruneVolumes, OperationLogin,
		OperationListContainers, OperationListNetworks, OperationListVolumes,
		OperationListObservedContainers, OperationListObservedNetworks,
		OperationListObservedVolumes, OperationListPocketContainers:
		if err := secretdelivery.ValidateReferences(request.SecretDeliveries); err != nil {
			return fmt.Errorf("OCI secret deliveries: %w", err)
		}
		return request.validateSecretDeliveries()
	default:
		return fmt.Errorf("unsupported OCI operation %q", request.Operation)
	}
}

func (request Request) validateSecretDeliveries() error {
	if len(request.SecretDeliveries) == 0 {
		return nil
	}
	declared := map[string]struct{}{}
	if request.Instance != nil {
		for _, key := range request.Instance.SecretEnvironmentKeys {
			declared[key] = struct{}{}
		}
	}
	if request.PasswordEnvironmentKey != "" {
		declared[request.PasswordEnvironmentKey] = struct{}{}
	}
	if len(declared) == 0 {
		return fmt.Errorf("OCI secret deliveries require a declared secret environment key")
	}
	for _, reference := range request.SecretDeliveries {
		if _, found := declared[reference.EnvironmentKey]; !found {
			return fmt.Errorf("OCI secret delivery environment key %q is not declared by the request", reference.EnvironmentKey)
		}
	}
	return nil
}
