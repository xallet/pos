package runtime

import (
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
	packageprotocol "github.com/akive/xallet/backend/protocol"
	packetprotocol "github.com/akive/xallet/backend/protocol/packet"
)

type EntityStatus = packagekernel.EntityStatus
type AccountLinkStatus = packagekernel.AccountLinkStatus
type AccountBindingStatus = packagekernel.AccountBindingStatus
type ApprovalPolicy = packagekernel.ApprovalPolicy
type DeliveryStatus = packagekernel.DeliveryStatus
type OperationStatus = packagekernel.OperationStatus
type ProfileIdentityKind = packagekernel.ProfileIdentityKind
type ProfileIdentityRole = packagekernel.ProfileIdentityRole
type Operation = packagekernel.Operation
type Entity = packagekernel.Entity
type EntityInput = packagekernel.EntityInput
type Profile = packagekernel.Profile
type ProfileIdentity = packagekernel.ProfileIdentity
type ProfileIdentityMembership = packagekernel.ProfileIdentityMembership
type ProfileInput = packagekernel.ProfileInput
type ProfileIdentityInput = packagekernel.ProfileIdentityInput
type EntitySecurityInput = packagekernel.EntitySecurityInput
type EntitySecurity = packagekernel.EntitySecurity
type EntityRecoverySeed = packagekernel.EntityRecoverySeed
type EntityRecoveryDescriptor = packagekernel.EntityRecoveryDescriptor
type EntityRecoveryBundle = packagekernel.EntityRecoveryBundle
type EntityComputerRegistration = packagekernel.EntityComputerRegistration
type ProfileSetupInput = packagekernel.ProfileSetupInput
type ProfileSetup = packagekernel.ProfileSetup
type AccountLink = packagekernel.AccountLink
type AccountLinkInput = packagekernel.AccountLinkInput
type AccountBinding = packagekernel.AccountBinding
type AccountBindingInput = packagekernel.AccountBindingInput
type NodeEndpoint = packagekernel.NodeEndpoint
type NodeEndpointInput = packagekernel.NodeEndpointInput
type Grant = packagekernel.Grant
type GrantInput = packagekernel.GrantInput
type ObservationGrant = packagekernel.ObservationGrant
type ObservationGrantInput = packagekernel.ObservationGrantInput
type ExternalRuntimeObservation = packagekernel.ExternalRuntimeObservation

const (
	packageRelationProvides = string(packageprotocol.RelationshipProvides)
	packageRelationRequires = string(packageprotocol.RelationshipRequires)
	packageRelationHosts    = string(packageprotocol.RelationshipHosts)
	packageRelationCreates  = string(packageprotocol.RelationshipCreates)
	packageRelationContains = string(packageprotocol.RelationshipContains)
	packageRelationObserves = string(packageprotocol.RelationshipObserves)
	packageRelationUses     = string(packageprotocol.RelationshipUses)
)

const (
	EntityActive              = packagekernel.EntityActive
	ProfileIdentityPerson     = packagekernel.ProfileIdentityPerson
	ProfileIdentityRecovery   = packagekernel.ProfileIdentityRecovery
	ProfileIdentityDelegate   = packagekernel.ProfileIdentityDelegate
	ProfileIdentityOwner      = packagekernel.ProfileIdentityOwner
	ProfileIdentityManager    = packagekernel.ProfileIdentityManager
	AccountPending            = packagekernel.AccountPending
	AccountActive             = packagekernel.AccountActive
	AccountDisabled           = packagekernel.AccountDisabled
	BindingOnline             = packagekernel.BindingOnline
	BindingOffline            = packagekernel.BindingOffline
	BindingDegraded           = packagekernel.BindingDegraded
	BindingDisabled           = packagekernel.BindingDisabled
	ApprovalAutomatic         = packagekernel.ApprovalAutomatic
	ApprovalEveryTime         = packagekernel.ApprovalEveryTime
	DeliveryPendingApproval   = packagekernel.DeliveryPendingApproval
	DeliveryQueued            = packagekernel.DeliveryQueued
	DeliveryWaitingTarget     = packagekernel.DeliveryWaitingTarget
	DeliveryDelivering        = packagekernel.DeliveryDelivering
	DeliveryRetryWait         = packagekernel.DeliveryRetryWait
	DeliveryDelivered         = packagekernel.DeliveryDelivered
	DeliveryFailed            = packagekernel.DeliveryFailed
	DeliveryRejected          = packagekernel.DeliveryRejected
	OperationAccepted         = packagekernel.OperationAccepted
	OperationRunning          = packagekernel.OperationRunning
	OperationCompleted        = packagekernel.OperationCompleted
	OperationBlocked          = packagekernel.OperationBlocked
	OperationRequiresApproval = packagekernel.OperationRequiresApproval
	OperationFailed           = packagekernel.OperationFailed
	OperationCancelled        = packagekernel.OperationCancelled
)

type AuditEntry = packagekernel.AuditEntry
type Route = packagekernel.Route
type RouteInput = packagekernel.RouteInput
type Delivery = packagekernel.Delivery
type QuarantinedEvent = packagekernel.QuarantinedEvent
type CanonicalEvent = packagekernel.CanonicalEvent
type EventObservation = packagekernel.EventObservation
type DeliveryEnvelope = packagekernel.DeliveryEnvelope
type ReplicationEvent = packagekernel.ReplicationEvent
type ReplicationBatchInput = packagekernel.ReplicationBatchInput
type ReplicationBatchResult = packagekernel.ReplicationBatchResult
type ReplicationPeerState = packagekernel.ReplicationPeerState

type HostRuntimeInventory struct {
	Schema   string `json:"schema"`
	NodeID   string `json:"nodeId"`
	EntityID string `json:"entityId"`
	// Computer describes privacy-safe facts observed from the node itself.
	// It does not contain host names, addresses, private profiles, cookies, or
	// any other account/session material. Node identity and declared
	// capabilities remain separate from this current observation.
	Computer      Computer                  `json:"computer"`
	Engines       []EngineInventory         `json:"engines"`
	Packages      []HostRuntimePackage      `json:"packages"`
	Workers       []HostRuntimeWorker       `json:"workers"`
	Containers    []HostRuntimeContainer    `json:"containers"`
	Packets       []HostRuntimePacket       `json:"packets"`
	Relations     []HostRuntimeRelation     `json:"relations"`
	Installations []HostRuntimeInstallation `json:"installationObservations,omitempty"`
	DisplayProbe  HostRuntimeDisplay        `json:"displayProbe"`
	ObservedAt    time.Time                 `json:"observedAt"`
}

// Computer is the observed execution environment of a node. It is
// deliberately narrower than a device fingerprint: it captures only the
// facts Xallet needs for safe runtime placement and capability selection.
// Link contexts are explicit capability attachments and are granted
// independently of installed Package observations.
type Computer struct {
	Schema              string                     `json:"schema"`
	Platform            string                     `json:"platform"`
	Architecture        string                     `json:"architecture"`
	Runtime             string                     `json:"runtime"`
	CPUCount            int                        `json:"cpuCount,omitempty"`
	CPUCapacity         float64                    `json:"cpuCapacity,omitempty"`
	MemoryCapacityBytes uint64                     `json:"memoryCapacityBytes,omitempty"`
	Containerized       bool                       `json:"containerized,omitempty"`
	Network             ComputerNetwork            `json:"network"`
	Processes           ComputerProcessObservation `json:"processes,omitempty"`
	Engines             []EngineInventory          `json:"engines,omitempty"`
	Packages            []HostRuntimePackage       `json:"packages,omitempty"`
	Workers             []HostRuntimeWorker        `json:"workers,omitempty"`
	Containers          []HostRuntimeContainer     `json:"containers,omitempty"`
	Packets             []HostRuntimePacket        `json:"packets,omitempty"`
	Installations       []HostRuntimeInstallation  `json:"installationObservations,omitempty"`
	// OCIResourceObservation describes the completeness of the most recent
	// read-only OCI Container, Network, and Volume enumeration. It is separate
	// from Computer inventory freshness: telemetry cannot make engine or Package
	// state fresh.
	OCIResourceObservation ComputerOCIResourceObservation `json:"ociResourceObservation,omitempty"`
	Relations              []HostRuntimeRelation          `json:"relations,omitempty"`
	DisplayProbe           HostRuntimeDisplay             `json:"displayProbe,omitempty"`
	Health                 ComputerHealth                 `json:"health"`
	// ObservationWarnings contains stable, privacy-safe names for selected
	// observers that could not contribute to this snapshot. It deliberately
	// excludes Package error text, native commands, paths, and credentials.
	ObservationWarnings []string `json:"observationWarnings,omitempty"`
	// GuestComputers are virtualized execution environments owned by this
	// Computer. They intentionally contain no guest network address, account,
	// or disk path. A guest's own Xallet host inventory remains authoritative
	// for its Packages once it is paired.
	GuestComputers []ComputerGuest `json:"guestComputers,omitempty"`
	// LinkContexts are consented, paired Link capability attachments. They
	// contain only Package/context identities and declared capabilities; the
	// selected Link Package owns any provider-specific meaning.
	LinkContexts []ComputerLinkContext `json:"linkContexts,omitempty"`
	ObservedAt   time.Time             `json:"observedAt"`
}

// ComputerNetwork reports routing-relevant network shape without
// copying private addresses, interface names, MAC addresses, or DNS state
// into the entity control plane.
type ComputerNetwork struct {
	InterfaceCount int  `json:"interfaceCount,omitempty"`
	Online         bool `json:"online"`
	PrivateNetwork bool `json:"privateNetwork"`
}

// ComputerProcessObservation preserves the useful shape of host process
// monitoring without turning a Computer record into a process listing. Names,
// PIDs, arguments, parents, and executable paths remain local-only data.
type ComputerProcessObservation struct {
	Status     string    `json:"status,omitempty"` // complete, unavailable, unsupported, timed-out
	Count      int       `json:"count,omitempty"`
	ObservedAt time.Time `json:"observedAt,omitempty"`
}

type ComputerOCIResourceObservation struct {
	// Complete is true only when every available OCI runtime completed every
	// supported resource-class scan. Per-class fields preserve which monitoring
	// capability is incomplete without conflating it with container pressure.
	Complete          bool                                 `json:"complete"`
	ContainerComplete bool                                 `json:"containerComplete"`
	NetworkComplete   bool                                 `json:"networkComplete"`
	VolumeComplete    bool                                 `json:"volumeComplete"`
	Engines           []ComputerContainerEngineObservation `json:"engines,omitempty"`
	ObservedAt        time.Time                            `json:"observedAt,omitempty"`
}

// ComputerContainerEngineObservation is a privacy-safe outcome for one
// runtime's read-only container scan. It intentionally omits the engine error
// text, container names, and native IDs; detailed runtime diagnostics belong
// to the engine inventory, not the replicated Computer record.
type ComputerContainerEngineObservation struct {
	EngineID        EngineID  `json:"engineId"`
	ContainerStatus string    `json:"containerStatus"` // complete, partial, unavailable, unsupported, timed-out
	NetworkStatus   string    `json:"networkStatus"`
	VolumeStatus    string    `json:"volumeStatus"`
	ObservedAt      time.Time `json:"observedAt"`
}

// ComputerHealth is the privacy-safe operational summary of a Computer. It is
// derived from fresh inventory each time that inventory is read; it never
// imports process arguments, addresses, native container IDs, or user data.
type ComputerHealth struct {
	Status                          string    `json:"status"`
	InventoryFresh                  bool      `json:"inventoryFresh"`
	AvailableRuntimeCount           int       `json:"availableRuntimeCount,omitempty"`
	ReadyRuntimeCount               int       `json:"readyRuntimeCount,omitempty"`
	PlacementReady                  bool      `json:"placementReady"`
	PlacementReasons                []string  `json:"placementReasons,omitempty"`
	ObservedContainerCount          int       `json:"observedContainerCount,omitempty"`
	ManagedContainerCount           int       `json:"managedContainerCount,omitempty"`
	ExternalContainerCount          int       `json:"externalContainerCount,omitempty"`
	ManagedNetworkCount             int       `json:"managedNetworkCount,omitempty"`
	ExternalNetworkCount            int       `json:"externalNetworkCount,omitempty"`
	ManagedVolumeCount              int       `json:"managedVolumeCount,omitempty"`
	ExternalVolumeCount             int       `json:"externalVolumeCount,omitempty"`
	UnhealthyContainerCount         int       `json:"unhealthyContainerCount,omitempty"`
	ExternalUnhealthyContainerCount int       `json:"externalUnhealthyContainerCount,omitempty"`
	ManagedCPUPercent               float64   `json:"managedCpuPercent,omitempty"`
	ManagedMemoryBytes              uint64    `json:"managedMemoryBytes,omitempty"`
	ManagedCPUMetricsObserved       bool      `json:"managedCpuMetricsObserved,omitempty"`
	ManagedMemoryMetricsObserved    bool      `json:"managedMemoryMetricsObserved,omitempty"`
	ExternalCPUPercent              float64   `json:"externalCpuPercent,omitempty"`
	ExternalMemoryBytes             uint64    `json:"externalMemoryBytes,omitempty"`
	ExternalCPUMetricsObserved      bool      `json:"externalCpuMetricsObserved,omitempty"`
	ExternalMemoryMetricsObserved   bool      `json:"externalMemoryMetricsObserved,omitempty"`
	ResourcePressureKnown           bool      `json:"resourcePressureKnown"`
	ResourcePressureReason          string    `json:"resourcePressureReason,omitempty"`
	Reasons                         []string  `json:"reasons,omitempty"`
	ObservedAt                      time.Time `json:"observedAt,omitempty"`
}

// ComputerLinkContext is a paired Link-node attachment to a host Computer.
// Its capabilities are an observed subset of the Link node's declared
// capabilities, so an event cannot grant new authority.
type ComputerLinkContext struct {
	ID             string    `json:"id"`
	ComputerNodeID string    `json:"computerNodeId"`
	PackageID      string    `json:"packageId"`
	LinkNodeID     string    `json:"linkNodeId"`
	Status         string    `json:"status"`
	Capabilities   []string  `json:"capabilities,omitempty"`
	ObservedAt     time.Time `json:"observedAt"`
}

// ComputerGuest is the parent Computer's privacy-safe observation of a
// virtualized Computer. ID is Xallet-owned and derives from the virtualizer
// Load; HostNodeID is filled only after a trusted guest xalletd is explicitly
// bound to this guest environment.
type ComputerGuest struct {
	ID                   string    `json:"id"`
	VirtualizerLoadID    string    `json:"virtualizerLoadId"`
	VirtualizerPackageID string    `json:"virtualizerPackageId"`
	Hypervisor           string    `json:"hypervisor"`
	HostNodeID           string    `json:"hostNodeId,omitempty"`
	Status               string    `json:"status"`
	ObservedAt           time.Time `json:"observedAt"`
}

type PackageRole string

const (
	PackageRoleOrganizer PackageRole = "organizer"
	PackageRoleManager   PackageRole = "manager"
	PackageRoleBuilder   PackageRole = "builder"
	PackageRoleWorker    PackageRole = "worker"
)

type HostRuntimePackage struct {
	Schema              string        `json:"schema"`
	ID                  string        `json:"id"`
	Name                string        `json:"name,omitempty"`
	Roles               []PackageRole `json:"roles"`
	SourceKind          string        `json:"sourceKind,omitempty"` // package, image, engine, virtualization, system
	Version             string        `json:"version,omitempty"`
	InstalledBy         string        `json:"installedBy,omitempty"`
	RuntimeID           EngineID      `json:"runtimeId,omitempty"`
	Capabilities        []string      `json:"capabilities,omitempty"`
	Ownership           string        `json:"ownership,omitempty"`
	Status              string        `json:"status,omitempty"`
	ObservedByPackageID string        `json:"observedByPackageId"`
	ObservedAt          time.Time     `json:"observedAt"`
}

// HostRuntimeWorker is a live instance of a Worker Package. It describes
// active work, never installed software. Process names and executable paths
// remain local and are not included in the entity graph.
type HostRuntimeWorker struct {
	Schema              string    `json:"schema"`
	ID                  string    `json:"id"`
	PackageID           string    `json:"packageId"`
	BuilderPackageID    string    `json:"builderPackageId,omitempty"`
	ContainerID         string    `json:"containerId,omitempty"`
	ManagerPackageID    string    `json:"managerPackageId,omitempty"`
	PID                 int       `json:"pid,omitempty"`
	Status              string    `json:"status"`
	Health              string    `json:"health,omitempty"`
	Ownership           string    `json:"ownership"`
	CPUPercent          float64   `json:"cpuPercent,omitempty"`
	MemoryBytes         uint64    `json:"memoryBytes,omitempty"`
	CPUObserved         bool      `json:"cpuObserved,omitempty"`
	MemoryObserved      bool      `json:"memoryObserved,omitempty"`
	ObservedByPackageID string    `json:"observedByPackageId"`
	ObservedAt          time.Time `json:"observedAt"`
}

// HostRuntimeContainer is an isolation boundary created and supervised by a
// Manager Package. It is not a software role and may contain zero or more
// Worker instances.
type HostRuntimeContainer struct {
	Schema              string    `json:"schema"`
	ID                  string    `json:"id"`
	ManagerPackageID    string    `json:"managerPackageId"`
	RuntimeID           EngineID  `json:"runtimeId,omitempty"`
	Status              string    `json:"status"`
	Health              string    `json:"health,omitempty"`
	Ownership           string    `json:"ownership"`
	CPUPercent          float64   `json:"cpuPercent,omitempty"`
	MemoryBytes         uint64    `json:"memoryBytes,omitempty"`
	CPUObserved         bool      `json:"cpuObserved,omitempty"`
	MemoryObserved      bool      `json:"memoryObserved,omitempty"`
	ObservedByPackageID string    `json:"observedByPackageId"`
	ObservedAt          time.Time `json:"observedAt"`
}

// HostRuntimePacket is one privacy-safe non-software part of a Computer.
// Organizer Packages observe Packets without copying paths, addresses,
// hardware serials, or other native identifiers into the Entity graph.
type HostRuntimePacket struct {
	Schema              string                            `json:"schema"`
	ID                  string                            `json:"id"`
	Kind                packetprotocol.Kind               `json:"kind"`
	Name                string                            `json:"name,omitempty"`
	Status              string                            `json:"status"`
	Capabilities        []string                          `json:"capabilities,omitempty"`
	Volume              *packetprotocol.VolumeSummary     `json:"volume,omitempty"`
	Network             *packetprotocol.NetworkSummary    `json:"network,omitempty"`
	Peripheral          *packetprotocol.PeripheralSummary `json:"peripheral,omitempty"`
	ObservedByPackageID string                            `json:"observedByPackageId"`
	ObservedAt          time.Time                         `json:"observedAt"`
}

type HostRuntimeRelation struct {
	Schema              string    `json:"schema"`
	From                string    `json:"from"`
	To                  string    `json:"to"`
	Kind                string    `json:"kind"`
	Evidence            []string  `json:"evidence,omitempty"`
	Confidence          string    `json:"confidence,omitempty"`
	ObservedByPackageID string    `json:"observedByPackageId"`
	ObservedAt          time.Time `json:"observedAt"`
}

type HostRuntimeInstallation struct {
	Schema              string    `json:"schema"`
	ID                  string    `json:"id"`
	PackageID           string    `json:"packageId"`
	Name                string    `json:"name"`
	Version             string    `json:"version,omitempty"`
	Status              string    `json:"status"`
	ObservedByPackageID string    `json:"observedByPackageId"`
	ObservedAt          time.Time `json:"observedAt"`
}

func packageHasRole(pkg HostRuntimePackage, role PackageRole) bool {
	for _, candidate := range pkg.Roles {
		if candidate == role {
			return true
		}
	}
	return false
}

type HostRuntimeDisplay struct {
	Platform      string                     `json:"platform"`
	Containerized bool                       `json:"containerized"`
	Native        bool                       `json:"native"`
	Capabilities  []string                   `json:"capabilities"`
	X11           HostRuntimeDisplayX11      `json:"x11"`
	Wayland       HostRuntimeDisplayWayland  `json:"wayland"`
	Recording     DisplayRecordingCapability `json:"recording"`
	Reason        string                     `json:"reason,omitempty"`
}

type HostRuntimeDisplayX11 struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
}

type HostRuntimeDisplayWayland struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
}

func (probe HostRuntimeDisplay) NodeCapabilities() []string {
	return uniqueSortedStrings(append([]string{}, probe.Capabilities...))
}

type LoadPlacementStatus string

const (
	LoadPlacementPlanned LoadPlacementStatus = "planned"
)

type LoadPlacement struct {
	LoadID          string              `json:"loadId"`
	PocketID        string              `json:"pocketId,omitempty"`
	ServiceID       string              `json:"serviceId"`
	EntityID        string              `json:"entityId"`
	TargetNodeID    string              `json:"targetNodeId"`
	GuestComputerID string              `json:"guestComputerId,omitempty"`
	PackageID       string              `json:"packageId,omitempty"`
	EngineID        EngineID            `json:"engineId"`
	Revision        int                 `json:"revision"`
	Status          LoadPlacementStatus `json:"status"`
	Reason          string              `json:"reason"`
	CreatedAt       time.Time           `json:"createdAt"`
	UpdatedAt       time.Time           `json:"updatedAt"`
}

// LoadFailoverAssessment is a read-only recovery decision for the current
// placement. It never changes placement or desired state; callers must still
// issue the explicit failover action after an eligible assessment.
type LoadFailoverAssessment struct {
	LoadID    string        `json:"loadId"`
	Placement LoadPlacement `json:"placement"`
	Eligible  bool          `json:"eligible"`
	Reason    string        `json:"reason,omitempty"`
	CheckedAt time.Time     `json:"checkedAt"`
}

// LoadFailoverResult describes an explicit recovery attempt. A replacement
// placement is durable even when starting it needs a separate approval; the
// caller can present that approval and retry the same operation afterwards.
type LoadFailoverResult struct {
	Placement     LoadPlacement            `json:"placement"`
	DesiredStatus LoadStatus               `json:"desiredStatus"`
	Approval      *LoadApproval            `json:"approval,omitempty"`
	Command       *RemoteLoadCommandRecord `json:"command,omitempty"`
	BlockedReason string                   `json:"blockedReason,omitempty"`
}

type LoadPlacementInput struct {
	PreferredNodeID string `json:"preferredNodeId,omitempty"`
	GuestComputerID string `json:"guestComputerId,omitempty"`
	// StorageHandoffID and TargetVolumeID are an explicit proof that a
	// transferable-local XSI volume was restored on the requested Computer.
	// They are never inferred from placement or from a portable Pocket file.
	StorageHandoffID string   `json:"storageHandoffId,omitempty"`
	TargetVolumeID   string   `json:"targetVolumeId,omitempty"`
	ExcludeNodeID    string   `json:"-"`
	ExcludeNodeIDs   []string `json:"-"`
}

// LoadPlacementMoveInput is the explicit, operator-facing storage move
// contract. The destination volume is already provisioned and restored; this
// request only changes the durable placement after XSI has recorded its
// signed handoff proof.
type LoadPlacementMoveInput struct {
	TargetNodeID     string `json:"targetNodeId"`
	TargetVolumeID   string `json:"targetVolumeId"`
	StorageHandoffID string `json:"storageHandoffId"`
}

type LoadPlacementMoveResult struct {
	Placement        LoadPlacement `json:"placement"`
	StorageHandoffID string        `json:"storageHandoffId"`
	TargetVolumeID   string        `json:"targetVolumeId"`
}

// LoadPlacementCapacity is a privacy-safe capacity explanation for one
// placement candidate. Values are aggregate observations only; it never
// exposes host paths, process identities, engine sockets, or native IDs.
type LoadPlacementCapacity struct {
	RequestedCPU         float64 `json:"requestedCpu,omitempty"`
	RequestedMemoryBytes uint64  `json:"requestedMemoryBytes,omitempty"`
	CPUCapacity          float64 `json:"cpuCapacity,omitempty"`
	MemoryCapacityBytes  uint64  `json:"memoryCapacityBytes,omitempty"`
	ManagedCPUPercent    float64 `json:"managedCpuPercent,omitempty"`
	ManagedMemoryBytes   uint64  `json:"managedMemoryBytes,omitempty"`
	PressureKnown        bool    `json:"pressureKnown"`
	PressureReason       string  `json:"pressureReason,omitempty"`
}

// LoadPlacementCandidate is a privacy-safe explanation of one Computer's
// suitability for an OCI or direct Worker Load. It never exposes engine
// sockets, native object IDs, paths, or raw probe output.
type LoadPlacementCandidate struct {
	ComputerNodeID   string                 `json:"computerNodeId"`
	PackageID        string                 `json:"packageId,omitempty"`
	BuilderPackageID string                 `json:"builderPackageId,omitempty"`
	EngineID         EngineID               `json:"engineId,omitempty"`
	Eligible         bool                   `json:"eligible"`
	Reason           string                 `json:"reason"`
	Capacity         *LoadPlacementCapacity `json:"capacity,omitempty"`
}

// LoadPlacementAssessment lets an operator inspect placement before changing
// durable placement state. It makes "why is this Load blocked?" answerable
// from the same Computer inventory the planner will use.
type LoadPlacementAssessment struct {
	LoadID        string                        `json:"loadId"`
	Candidates    []LoadPlacementCandidate      `json:"candidates"`
	Selected      *LoadPlacementCandidate       `json:"selected,omitempty"`
	Resolution    packagekernel.ResolutionTrail `json:"resolution,omitempty"`
	CheckedAt     time.Time                     `json:"checkedAt"`
	BlockedReason string                        `json:"blockedReason,omitempty"`
}

type LoadReplicaMember struct {
	Ordinal   int           `json:"ordinal"`
	LoadID    string        `json:"loadId"`
	Placement LoadPlacement `json:"placement"`
}

type LoadReplicaSet struct {
	ParentLoadID    string              `json:"parentLoadId"`
	ServiceID       string              `json:"serviceId"`
	DesiredReplicas int                 `json:"desiredReplicas"`
	Members         []LoadReplicaMember `json:"members"`
	UpdatedAt       time.Time           `json:"updatedAt"`
}

type EntityIngressTLSMode string

const (
	EntityIngressTLSOptional EntityIngressTLSMode = "optional"
	EntityIngressTLSRequired EntityIngressTLSMode = "required"
)

type EntityIngress struct {
	ID               string               `json:"id"`
	EntityID         string               `json:"entityId"`
	Name             string               `json:"name"`
	Hostname         string               `json:"hostname,omitempty"`
	PathPrefix       string               `json:"pathPrefix"`
	TargetCapability string               `json:"targetCapability"`
	TLS              EntityIngressTLSMode `json:"tls"`
	Enabled          bool                 `json:"enabled"`
	CreatedAt        time.Time            `json:"createdAt"`
	UpdatedAt        time.Time            `json:"updatedAt"`
}

type EntityIngressInput struct {
	ID               string               `json:"id,omitempty"`
	Name             string               `json:"name"`
	Hostname         string               `json:"hostname,omitempty"`
	PathPrefix       string               `json:"pathPrefix,omitempty"`
	TargetCapability string               `json:"targetCapability"`
	TLS              EntityIngressTLSMode `json:"tls,omitempty"`
	Enabled          *bool                `json:"enabled,omitempty"`
}

type LoadGrant = packagekernel.LoadGrant
type LoadGrantInput = packagekernel.LoadGrantInput
type PocketGrant = packagekernel.PocketGrant
type PocketGrantInput = packagekernel.PocketGrantInput
type LoadApprovalStatus = packagekernel.LoadApprovalStatus

const (
	LoadApprovalPending  = packagekernel.LoadApprovalPending
	LoadApprovalApproved = packagekernel.LoadApprovalApproved
	LoadApprovalRejected = packagekernel.LoadApprovalRejected
)

type LoadApproval = packagekernel.LoadApproval
type PocketApproval = packagekernel.PocketApproval

type LoadObservation struct {
	LoadID            string               `json:"loadId"`
	PocketID          string               `json:"pocketId,omitempty"`
	ItemID            string               `json:"itemId,omitempty"`
	Kind              PocketItemKind       `json:"kind,omitempty"`
	ServiceID         string               `json:"serviceId"`
	EntityID          string               `json:"entityId"`
	NodeID            string               `json:"nodeId"`
	PlacementRevision int                  `json:"placementRevision"`
	BuilderPackageID  string               `json:"builderPackageId,omitempty"`
	DesiredStatus     LoadStatus           `json:"desiredStatus"`
	Status            LoadStatus           `json:"status"`
	Message           string               `json:"message,omitempty"`
	Health            HealthState          `json:"health"`
	InstanceCount     int                  `json:"instanceCount,omitempty"`
	Process           *ProcessState        `json:"process,omitempty"`
	VirtualMachine    *VirtualMachineState `json:"virtualMachine,omitempty"`
	ObservedAt        time.Time            `json:"observedAt"`
}

type LoadLease struct {
	LoadID       string    `json:"loadId"`
	PocketID     string    `json:"pocketId,omitempty"`
	EntityID     string    `json:"entityId"`
	HolderNodeID string    `json:"holderNodeId"`
	Token        string    `json:"token"`
	ExpiresAt    time.Time `json:"expiresAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

type RouteLeaseStatus = packagekernel.RouteLeaseStatus

const (
	RouteLeaseActive   = packagekernel.RouteLeaseActive
	RouteLeaseReleased = packagekernel.RouteLeaseReleased
	RouteLeaseExpired  = packagekernel.RouteLeaseExpired
)

type RouteLease = packagekernel.RouteLease

type RemoteLoadCommandInput struct {
	SourceNodeID      string `json:"sourceNodeId"`
	LoadID            string `json:"loadId"`
	PocketID          string `json:"pocketId,omitempty"`
	GuestComputerID   string `json:"guestComputerId,omitempty"`
	PlacementRevision int    `json:"placementRevision"`
	// Placement is the coordinator-authorized target placement. It lets a
	// target safely admit the command before the normal placement replication
	// stream has delivered the same record.
	Placement *LoadPlacement `json:"placement"`
	// PocketIntent is present only for a Pocket-scoped Load. It contains the
	// portable declaration required to materialize the target's inert Pocket
	// context before the signed command activates its Load.
	PocketScoped  bool          `json:"pocketScoped,omitempty"`
	PocketIntent  *PocketIntent `json:"pocketIntent,omitempty"`
	DesiredStatus LoadStatus    `json:"desiredStatus"`
	ApprovalID    string        `json:"approvalId,omitempty"`
	// Approval is the coordinator-approved off-device authorization. Including
	// it removes the first-command race with ordinary approval replication.
	Approval       *LoadApproval `json:"approval,omitempty"`
	IdempotencyKey string        `json:"idempotencyKey"`
	Signature      string        `json:"signature"`
}

type RemoteLoadCommandRecord = packagekernel.RemoteLoadCommandRecord

type RemoteLoadLogInput struct {
	SourceNodeID      string `json:"sourceNodeId"`
	LoadID            string `json:"loadId"`
	PocketID          string `json:"pocketId,omitempty"`
	PlacementRevision int    `json:"placementRevision"`
	ApprovalID        string `json:"approvalId"`
	Tail              int    `json:"tail"`
	Nonce             string `json:"nonce"`
	Signature         string `json:"signature"`
}

type RemoteLoadLogResult struct {
	LoadID     string    `json:"loadId"`
	PocketID   string    `json:"pocketId,omitempty"`
	NodeID     string    `json:"nodeId"`
	Logs       []string  `json:"logs"`
	ObservedAt time.Time `json:"observedAt"`
}

// RemoteLoadExecInput is the signed host-to-host request for executing an
// argument vector in a running Container Load. It deliberately carries the
// stable Xallet Load identity and replica ordinal, never an engine-native
// Container ID or shell string.
type RemoteLoadExecInput struct {
	SourceNodeID      string        `json:"sourceNodeId"`
	LoadID            string        `json:"loadId"`
	PocketID          string        `json:"pocketId,omitempty"`
	PlacementRevision int           `json:"placementRevision"`
	ApprovalID        string        `json:"approvalId"`
	Replica           int           `json:"replica,omitempty"`
	Command           []string      `json:"command"`
	Nonce             string        `json:"nonce"`
	Approval          *LoadApproval `json:"approval,omitempty"`
	Signature         string        `json:"signature"`
}

type RemoteLoadExecResult struct {
	LoadID     string    `json:"loadId"`
	PocketID   string    `json:"pocketId,omitempty"`
	NodeID     string    `json:"nodeId"`
	Replica    int       `json:"replica"`
	Output     string    `json:"output,omitempty"`
	ObservedAt time.Time `json:"observedAt"`
}

// WorkerHandoffCommandInput is the signed host-to-host envelope. The
// protocol request is neutral; PocketIntent is the portable declaration used
// to materialize the target's local Load and is never interpreted as an
// executable command by the transport.
type WorkerHandoffCommandInput struct {
	HandoffID    string                               `json:"handoffId"`
	SourceLoadID string                               `json:"sourceLoadId"`
	Request      packageprotocol.WorkerHandoffRequest `json:"request"`
	PocketScoped bool                                 `json:"pocketScoped,omitempty"`
	PocketIntent *PocketIntent                        `json:"pocketIntent,omitempty"`
	Approval     *LoadApproval                        `json:"approval,omitempty"`
	Checkpoint   *packageprotocol.WorkerCheckpoint    `json:"checkpoint,omitempty"`
	Signature    string                               `json:"signature"`
}

type WorkerHandoffActivationInput struct {
	HandoffID    string `json:"handoffId"`
	SourceNodeID string `json:"sourceNodeId"`
	Signature    string `json:"signature"`
}

type WorkerHandoffCancelInput struct {
	HandoffID    string `json:"handoffId"`
	SourceNodeID string `json:"sourceNodeId"`
	Signature    string `json:"signature"`
}
