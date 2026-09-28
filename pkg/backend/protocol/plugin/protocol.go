// Package pluginprotocol defines the versioned process contract between xalletd and
// separately installed Xallet Packages.
package pluginprotocol

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	packageprotocol "github.com/xallet/xallet/protocol"
	hostprotocol "github.com/xallet/xallet/protocol/host"
	packetprotocol "github.com/xallet/xallet/protocol/packet"
	workerprotocol "github.com/xallet/xallet/protocol/worker"
)

const Version = "xallet.plugin.v1"

type Kind string

const (
	// KindWorker identifies active work performed by a Worker Package.
	KindWorker Kind = "worker"
	// KindOrganizer identifies a control-plane provider that plans, applies,
	// observes, and removes the Items assigned to it. Organizers are not live
	// Loads themselves; their resource observations update those remote Loads.
	KindOrganizer Kind = "organizer"
	// KindManager identifies an app, installer, or engine that creates,
	// supervises, or provides Packages.
	KindManager     Kind = "manager"
	KindVirtualizer Kind = "virtualizer"
	KindContainer   Kind = "container"
	// KindPackage identifies a plugin that observes or provides Packages.
	KindPackage Kind = "package"
	// KindInterface identifies a Package that exposes an external protocol.
	// This is an invocation kind, not a fifth Package role; the Package still
	// declares its Organizer, Manager, Builder, or Worker role separately.
	KindInterface Kind = "interface"
	KindNetwork   Kind = "network"
	KindStorage   Kind = "storage"
)

const (
	OperationHandshake        = "handshake"
	OperationValidate         = "validate"
	OperationPlan             = "plan"
	OperationApply            = "apply"
	OperationObserve          = "observe"
	OperationUpdate           = "update"
	OperationRemove           = "remove"
	OperationHealth           = "health"
	OperationCheckpointExport = "checkpoint.export"
	OperationCheckpointImport = "checkpoint.import"
	// OperationEventConsume invokes a Package's selected event-consumer
	// surface. It is distinct from a generic action so hosts can authorize and
	// compose outbound event delivery independently.
	OperationEventConsume = "event.consume"
	// OperationInterfaceHTTP carries one authenticated HTTP request to an
	// external Interface Package. The HTTP boundary is still owned by
	// xalletd; the Package owns only presentation and protocol translation.
	OperationInterfaceHTTP = "interface.http"
	// OperationInterfaceFacadeCall is the private host-facade callback used by
	// an external Interface Package. It is never exposed as an HTTP endpoint.
	OperationInterfaceFacadeCall = "interface.facade.call"
)

type Capability string

const (
	CapabilityValidate         = "validate"
	CapabilityPlan             = "plan"
	CapabilityApply            = "apply"
	CapabilityObserve          = "observe"
	CapabilityUpdate           = "update"
	CapabilityRemove           = "remove"
	CapabilityHealth           = "health"
	CapabilityCheckpointExport = OperationCheckpointExport
	CapabilityCheckpointImport = OperationCheckpointImport
	CapabilityEventConsume     = OperationEventConsume
	CapabilityInterfaceHTTP    = OperationInterfaceHTTP
	CapabilityInterfaceFacade  = OperationInterfaceFacadeCall
)

// Surface identifies the kind of boundary a Package exposes. A Package may
// expose more than one surface, but each operation still declares the one
// surface being used so the kernel can authorize it narrowly.
type Surface string

const (
	SurfaceObservation    Surface = "observation"
	SurfaceAction         Surface = "action"
	SurfaceReconciliation Surface = "reconciliation"
	SurfaceInterface      Surface = "interface"
	SurfaceEventSource    Surface = "event-source"
	SurfaceEventConsumer  Surface = "event-consumer"
	SurfaceStorage        Surface = "storage"
	SurfaceTransport      Surface = "transport"
)

type Requirement struct {
	PackageID  string `json:"packageId,omitempty"`
	Version    string `json:"version,omitempty"`
	Capability string `json:"capability,omitempty"`
	Role       string `json:"role,omitempty"`
}

type Descriptor struct {
	ID            string                                `json:"id"`
	Version       string                                `json:"version"`
	Protocol      string                                `json:"protocol"`
	Roles         []string                              `json:"roles,omitempty"`
	Kinds         []Kind                                `json:"kinds"`
	Surfaces      []Surface                             `json:"surfaces,omitempty"`
	Capabilities  []string                              `json:"capabilities"`
	Provides      []string                              `json:"provides,omitempty"`
	Requires      []Requirement                         `json:"requires,omitempty"`
	Relationships []packageprotocol.PackageRelationship `json:"relationships,omitempty"`
	SecretRefs    []packageprotocol.SecretReference     `json:"secretRefs,omitempty"`
	Permissions   []string                              `json:"permissions,omitempty"`
	Platforms     []string                              `json:"platforms,omitempty"`
}

// Request carries intent and provider-neutral identity. Credentials remain in
// the Package process environment or secret manager and never cross this
// wire.
type Request struct {
	Protocol  string  `json:"protocol"`
	RequestID string  `json:"requestId"`
	Operation string  `json:"operation"`
	Surface   Surface `json:"surface,omitempty"`
	Plugin    string  `json:"plugin,omitempty"`
	PackageID string  `json:"packageId,omitempty"`
	// TargetPackageID identifies the product Package being run or produced by
	// the selected implementation Package. It is intentionally separate from
	// PackageID, which identifies the Package crossing this protocol boundary.
	TargetPackageID string `json:"targetPackageId,omitempty"`
	NodeID          string `json:"nodeId,omitempty"`
	WorkerID        string `json:"workerId,omitempty"`
	// BuilderPackageID identifies the exact Builder Package selected by the
	// kernel for this Worker action. It is distinct from the Worker Package.
	BuilderPackageID  string                                `json:"builderPackageId,omitempty"`
	ContainerID       string                                `json:"containerId,omitempty"`
	ApprovalID        string                                `json:"approvalId,omitempty"`
	CapabilityContext []string                              `json:"capabilityContext,omitempty"`
	Authorization     *packageprotocol.AuthorizationContext `json:"authorization,omitempty"`
	HostDecisions     []hostprotocol.EnforcementDecision    `json:"hostDecisions,omitempty"`
	SecretRefs        []packageprotocol.SecretReference     `json:"secretRefs,omitempty"`
	Deadline          time.Time                             `json:"deadline,omitempty"`
	Provider          string                                `json:"provider,omitempty"`
	Component         string                                `json:"component,omitempty"`
	Kind              Kind                                  `json:"kind,omitempty"`
	PocketID          string                                `json:"pocketId,omitempty"`
	ItemID            string                                `json:"itemId,omitempty"`
	LoadID            string                                `json:"loadId,omitempty"`
	ServiceID         string                                `json:"serviceId,omitempty"`
	Project           string                                `json:"project,omitempty"`
	WorkDir           string                                `json:"workDir,omitempty"`
	Command           string                                `json:"command,omitempty"`
	Args              []string                              `json:"args,omitempty"`
	RemoveCommand     string                                `json:"removeCommand,omitempty"`
	RemoveArgs        []string                              `json:"removeArgs,omitempty"`
	// Intent carries provider-neutral JSON for a higher-level reconciliation
	// request, such as the complete declared Pocket sent to an organizer. It
	// deliberately excludes credentials; those remain in the Package
	// environment or a secret manager.
	Intent     json.RawMessage                   `json:"intent,omitempty"`
	Checkpoint *packageprotocol.WorkerCheckpoint `json:"checkpoint,omitempty"`
}

type Result struct {
	Status  string `json:"status,omitempty"`
	Message string `json:"message,omitempty"`
	Output  string `json:"output,omitempty"`
	// Payload carries a typed, provider-neutral response for Package
	// contracts that need more than the common status projection. It remains
	// JSON so the protocol package does not import provider implementations.
	Payload     json.RawMessage                   `json:"payload,omitempty"`
	NativeID    string                            `json:"nativeId,omitempty"`
	Endpoint    string                            `json:"endpoint,omitempty"`
	Observation *Observation                      `json:"observation,omitempty"`
	Plan        *Plan                             `json:"plan,omitempty"`
	Checkpoint  *packageprotocol.WorkerCheckpoint `json:"checkpoint,omitempty"`
	// Events are safe, typed facts emitted by a Worker Package. They are
	// persisted and routed by xalletd; native execution details stay in the
	// Worker process.
	Events []workerprotocol.Event `json:"events,omitempty"`
}

// ResourceObservation identifies a remote resource produced for one Pocket
// Item. Organizers use it when an Item's Load is deployed outside xalletd,
// such as a Cloudflare Worker created through Terraform.
type ResourceObservation struct {
	ItemID   string `json:"itemId"`
	NativeID string `json:"nativeId,omitempty"`
	Endpoint string `json:"endpoint,omitempty"`
	Status   string `json:"status,omitempty"`
	Health   string `json:"health,omitempty"`
	Ready    bool   `json:"ready,omitempty"`
}

// PackageObservation identifies one observed software Package. It is kept
// separate from ResourceObservation because a Package is installed software
// on a Computer, not a provider resource belonging to a Pocket Item.
type PackageObservation struct {
	ID           string    `json:"id"`
	Name         string    `json:"name,omitempty"`
	Kind         string    `json:"kind,omitempty"`
	SourceKind   string    `json:"sourceKind,omitempty"`
	RuntimeID    string    `json:"runtimeId,omitempty"`
	Roles        []string  `json:"roles,omitempty"`
	Version      string    `json:"version,omitempty"`
	Status       string    `json:"status,omitempty"`
	Health       string    `json:"health,omitempty"`
	Ready        bool      `json:"ready,omitempty"`
	Capabilities []string  `json:"capabilities,omitempty"`
	ObservedAt   time.Time `json:"observedAt,omitempty"`
}

// InstallationObservation records software found through a Manager Package.
// It is an observation of installed software, not a request to install it.
type InstallationObservation struct {
	ID         string    `json:"id"`
	PackageID  string    `json:"packageId"`
	Name       string    `json:"name"`
	Version    string    `json:"version,omitempty"`
	Status     string    `json:"status,omitempty"`
	ObservedAt time.Time `json:"observedAt,omitempty"`
}

// PackageRelationObservation carries a normalized relationship discovered by
// a Package, such as an installer providing an installed software Package.
type PackageRelationObservation struct {
	From       string    `json:"from"`
	To         string    `json:"to"`
	Kind       string    `json:"kind"`
	Evidence   []string  `json:"evidence,omitempty"`
	Confidence string    `json:"confidence,omitempty"`
	ObservedAt time.Time `json:"observedAt,omitempty"`
}

// WorkerObservation identifies active work performed by a Worker Package.
// It contains lifecycle identity and placement only; command lines, paths,
// process IDs, and provider-native output remain inside the Worker Package.
type WorkerObservation struct {
	ID               string    `json:"id"`
	PackageID        string    `json:"packageId"`
	BuilderPackageID string    `json:"builderPackageId,omitempty"`
	ContainerID      string    `json:"containerId,omitempty"`
	ManagerPackageID string    `json:"managerPackageId,omitempty"`
	Status           string    `json:"status"`
	Health           string    `json:"health,omitempty"`
	Ownership        string    `json:"ownership,omitempty"`
	ObservedAt       time.Time `json:"observedAt,omitempty"`
}

// Observation is a provider-normalized summary of the resources reconciled
// by an organizer. Native provider payloads stay with the Package; xalletd
// receives only the stable identifiers and health/readiness shape it needs to
// present Pocket state.
type Observation struct {
	ResourceCount int                          `json:"resourceCount,omitempty"`
	DesiredCount  int                          `json:"desiredCount,omitempty"`
	ReadyCount    int                          `json:"readyCount,omitempty"`
	NativeIDs     []string                     `json:"nativeIds,omitempty"`
	Resources     []ResourceObservation        `json:"resources,omitempty"`
	Packages      []PackageObservation         `json:"packages,omitempty"`
	Installations []InstallationObservation    `json:"installations,omitempty"`
	Relations     []PackageRelationObservation `json:"relations,omitempty"`
	Workers       []WorkerObservation          `json:"workers,omitempty"`
	Packets       []packetprotocol.Observation `json:"packets,omitempty"`
}

// PlanChange is the safe, provider-neutral description of one desired-state
// change returned by an Organizer. Provider commands, paths, credentials,
// and native resource payloads remain inside the Organizer Package.
type PlanChange struct {
	ID       string `json:"id"`
	Action   string `json:"action"`
	Resource string `json:"resource,omitempty"`
	Summary  string `json:"summary,omitempty"`
}

// Plan is the normalized reconciliation result for a plan operation. The
// kernel uses RequiresApproval to gate the subsequent environment mutation;
// it never interprets provider-specific fields.
type Plan struct {
	ID               string       `json:"id"`
	Status           string       `json:"status,omitempty"`
	RequiresApproval bool         `json:"requiresApproval,omitempty"`
	Changes          []PlanChange `json:"changes,omitempty"`
}

func (plan Plan) Validate() error {
	if strings.TrimSpace(plan.ID) == "" {
		return fmt.Errorf("Package plan id is required")
	}
	if len(plan.Changes) > 4096 {
		return fmt.Errorf("Package plan contains too many changes")
	}
	for _, change := range plan.Changes {
		if strings.TrimSpace(change.ID) == "" || strings.TrimSpace(change.Action) == "" {
			return fmt.Errorf("Package plan change requires id and action")
		}
		if len(change.Summary) > 2048 {
			return fmt.Errorf("Package plan change summary is too long")
		}
	}
	return nil
}

type Response struct {
	Protocol  string      `json:"protocol"`
	RequestID string      `json:"requestId"`
	OK        bool        `json:"ok"`
	Error     string      `json:"error,omitempty"`
	Plugin    *Descriptor `json:"plugin,omitempty"`
	Result    *Result     `json:"result,omitempty"`
}

type Handler func(Request) Response

func NewResponse(request Request, result Result) Response {
	return Response{Protocol: Version, RequestID: request.RequestID, OK: true, Result: &result}
}

func NewHandshakeResponse(request Request, descriptor Descriptor) Response {
	descriptor.Protocol = Version
	return Response{Protocol: Version, RequestID: request.RequestID, OK: true, Plugin: &descriptor}
}

func ErrorResponse(request Request, err error) Response {
	message := "plugin request failed"
	if err != nil {
		message = err.Error()
	}
	return Response{Protocol: Version, RequestID: request.RequestID, Error: message}
}

// ValidateResponse enforces the response envelope and the observation privacy
// boundary shared by every Package transport. Provider-native command output
// is not an observation and must stay inside the Package process.
func ValidateResponse(request Request, response Response) error {
	if response.Protocol != Version {
		return fmt.Errorf("unsupported plugin response protocol %q", response.Protocol)
	}
	if response.RequestID != request.RequestID {
		return fmt.Errorf("plugin response request id %q does not match %q", response.RequestID, request.RequestID)
	}
	if response.OK && response.Error != "" {
		return fmt.Errorf("successful plugin response contains an error")
	}
	if !response.OK && response.Error == "" {
		return fmt.Errorf("failed plugin response is missing an error")
	}
	if (request.Operation == OperationObserve || request.Operation == OperationHealth || request.Operation == OperationEventConsume) && response.Result != nil && strings.TrimSpace(response.Result.Output) != "" {
		return fmt.Errorf("%s response contains raw provider output", request.Operation)
	}
	if response.Result != nil && response.Result.Checkpoint != nil {
		if err := response.Result.Checkpoint.Validate(); err != nil {
			return fmt.Errorf("plugin checkpoint: %w", err)
		}
		if response.Result.Checkpoint.PackageID != request.PackageID || response.Result.Checkpoint.WorkerID != request.WorkerID {
			return fmt.Errorf("plugin checkpoint identity does not match request")
		}
	}
	if response.Result != nil {
		if response.Result.Observation != nil {
			if len(response.Result.Observation.Packets) > 4096 {
				return fmt.Errorf("plugin observation contains too many Packets")
			}
			for _, packet := range response.Result.Observation.Packets {
				if err := packet.Validate(); err != nil {
					return fmt.Errorf("plugin Packet observation: %w", err)
				}
			}
		}
		if response.Result.Plan != nil {
			if err := response.Result.Plan.Validate(); err != nil {
				return fmt.Errorf("plugin plan: %w", err)
			}
		}
		if len(response.Result.Events) > 0 && request.Kind != KindWorker {
			return fmt.Errorf("non-Worker Package returned Worker events")
		}
		for _, event := range response.Result.Events {
			if err := event.Validate(); err != nil {
				return fmt.Errorf("plugin Worker event: %w", err)
			}
			if event.PackageID != request.PackageID {
				return fmt.Errorf("plugin Worker event Package identity does not match request")
			}
			if request.WorkerID != "" && event.WorkerID != request.WorkerID {
				return fmt.Errorf("plugin Worker event Worker identity does not match request")
			}
			if event.LoadID != "" && request.LoadID != "" && event.LoadID != request.LoadID {
				return fmt.Errorf("plugin Worker event Load identity does not match request")
			}
		}
	}
	return nil
}

func SurfaceForOperation(operation string) Surface {
	switch strings.TrimSpace(operation) {
	case OperationValidate, OperationPlan, OperationUpdate:
		return SurfaceReconciliation
	case OperationApply, OperationRemove, OperationCheckpointExport, OperationCheckpointImport:
		return SurfaceAction
	case OperationObserve, OperationHealth:
		return SurfaceObservation
	case OperationEventConsume:
		return SurfaceEventConsumer
	case OperationInterfaceHTTP:
		return SurfaceInterface
	case OperationInterfaceFacadeCall:
		return SurfaceInterface
	default:
		return ""
	}
}

func (descriptor Descriptor) Validate() error {
	if strings.TrimSpace(descriptor.ID) == "" || strings.TrimSpace(descriptor.Version) == "" {
		return fmt.Errorf("plugin descriptor requires id and version")
	}
	if descriptor.Protocol != "" && descriptor.Protocol != Version {
		return fmt.Errorf("plugin descriptor uses unsupported protocol %q", descriptor.Protocol)
	}
	if err := packageprotocol.ValidateSecretReferences(descriptor.SecretRefs); err != nil {
		return fmt.Errorf("plugin descriptor: %w", err)
	}
	seen := make(map[Surface]struct{}, len(descriptor.Surfaces))
	for _, surface := range descriptor.Surfaces {
		if !surfaceValid(surface) {
			return fmt.Errorf("plugin descriptor has unsupported surface %q", surface)
		}
		if _, exists := seen[surface]; exists {
			return fmt.Errorf("plugin descriptor declares surface %q more than once", surface)
		}
		seen[surface] = struct{}{}
	}
	return nil
}

func DescriptorSurfaces(surfaces ...Surface) []Surface {
	result := make([]Surface, 0, len(surfaces))
	seen := make(map[Surface]struct{}, len(surfaces))
	for _, surface := range surfaces {
		if !surfaceValid(surface) {
			continue
		}
		if _, exists := seen[surface]; exists {
			continue
		}
		seen[surface] = struct{}{}
		result = append(result, surface)
	}
	return result
}

func ValidateSurface(surface Surface) error {
	if !surfaceValid(surface) {
		return fmt.Errorf("unsupported plugin surface %q", surface)
	}
	return nil
}

func surfaceValid(surface Surface) bool {
	switch surface {
	case SurfaceObservation, SurfaceAction, SurfaceReconciliation,
		SurfaceInterface, SurfaceEventSource, SurfaceEventConsumer,
		SurfaceStorage, SurfaceTransport:
		return true
	default:
		return false
	}
}

// Serve handles one request per process. Long-running Packages can use the
// persistent local IPC transport without changing this wire contract.
func Serve(in io.Reader, out io.Writer, handler Handler) error {
	var request Request
	if err := json.NewDecoder(in).Decode(&request); err != nil {
		return fmt.Errorf("decode plugin request: %w", err)
	}
	response := handler(request)
	if response.Protocol == "" {
		response.Protocol = Version
	}
	return json.NewEncoder(out).Encode(response)
}

func Validate(request Request) error {
	if request.Protocol != Version {
		return fmt.Errorf("unsupported plugin protocol %q", request.Protocol)
	}
	if strings.TrimSpace(request.RequestID) == "" {
		return fmt.Errorf("plugin request id is required")
	}
	if strings.TrimSpace(request.Operation) == "" {
		return fmt.Errorf("plugin operation is required")
	}
	if request.Surface != "" && !surfaceValid(request.Surface) {
		return fmt.Errorf("unsupported plugin surface %q", request.Surface)
	}
	if err := packageprotocol.ValidateSecretReferences(request.SecretRefs); err != nil {
		return fmt.Errorf("plugin request: %w", err)
	}
	if request.Checkpoint != nil {
		if err := request.Checkpoint.Validate(); err != nil {
			return fmt.Errorf("plugin request checkpoint: %w", err)
		}
		if request.Checkpoint.PackageID != request.PackageID || request.Checkpoint.WorkerID != request.WorkerID {
			return fmt.Errorf("plugin request checkpoint identity does not match request")
		}
	}
	if request.Operation == OperationCheckpointImport && request.Checkpoint == nil {
		return fmt.Errorf("checkpoint import requires a checkpoint")
	}
	if request.Authorization != nil {
		if err := request.Authorization.Validate(); err != nil {
			return fmt.Errorf("plugin authorization: %w", err)
		}
		if request.Authorization.PackageID != "" && request.PackageID != "" && request.Authorization.PackageID != request.PackageID {
			return fmt.Errorf("plugin authorization Package id does not match request")
		}
		if request.Authorization.Action != request.Operation {
			return fmt.Errorf("plugin authorization action does not match request operation")
		}
		if request.Authorization.NodeID != "" && request.Authorization.NodeID != request.NodeID {
			return fmt.Errorf("plugin authorization Node id does not match request")
		}
		if request.Authorization.WorkerID != "" && request.Authorization.WorkerID != request.WorkerID {
			return fmt.Errorf("plugin authorization Worker id does not match request")
		}
		if request.Authorization.BuilderPackageID != request.BuilderPackageID {
			return fmt.Errorf("plugin authorization Builder Package id does not match request")
		}
		if request.Authorization.ContainerID != "" && request.Authorization.ContainerID != request.ContainerID {
			return fmt.Errorf("plugin authorization Container id does not match request")
		}
		if request.Authorization.ApprovalID != "" && request.ApprovalID != "" && request.Authorization.ApprovalID != request.ApprovalID {
			return fmt.Errorf("plugin authorization approval does not match request")
		}
	}
	if expected := SurfaceForOperation(request.Operation); request.Surface != "" && expected != "" && request.Surface != expected {
		return fmt.Errorf("plugin operation %q must use %s surface", request.Operation, expected)
	}
	if request.Operation != OperationHandshake && strings.TrimSpace(request.Plugin) == "" {
		return fmt.Errorf("plugin id is required")
	}
	return nil
}
