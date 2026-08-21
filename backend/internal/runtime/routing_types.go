package runtime

import (
	"encoding/json"
	"time"
)

type EntityStatus string
type AccountLinkStatus string
type AccountBindingStatus string
type ApprovalPolicy string
type DeliveryStatus string
type OperationStatus string
type ProfileIdentityKind string
type ProfileIdentityRole string

const (
	EntityActive EntityStatus = "active"

	ProfileIdentityPerson   ProfileIdentityKind = "person"
	ProfileIdentityRecovery ProfileIdentityKind = "recovery"
	ProfileIdentityDelegate ProfileIdentityKind = "delegate"
	ProfileIdentityOwner    ProfileIdentityRole = "owner"
	ProfileIdentityManager  ProfileIdentityRole = "manager"

	AccountPending  AccountLinkStatus    = "pending"
	AccountActive   AccountLinkStatus    = "active"
	AccountDisabled AccountLinkStatus    = "disabled"
	BindingOnline   AccountBindingStatus = "online"
	BindingOffline  AccountBindingStatus = "offline"
	BindingDegraded AccountBindingStatus = "degraded"
	BindingDisabled AccountBindingStatus = "disabled"

	ApprovalAutomatic ApprovalPolicy = "automatic"
	ApprovalEveryTime ApprovalPolicy = "every-time"

	DeliveryPendingApproval DeliveryStatus = "pending_approval"
	DeliveryQueued          DeliveryStatus = "queued"
	DeliveryWaitingTarget   DeliveryStatus = "waiting_target"
	DeliveryDelivering      DeliveryStatus = "delivering"
	DeliveryRetryWait       DeliveryStatus = "retry_wait"
	DeliveryDelivered       DeliveryStatus = "delivered"
	DeliveryFailed          DeliveryStatus = "failed"
	DeliveryRejected        DeliveryStatus = "rejected"

	OperationAccepted         OperationStatus = "accepted"
	OperationRunning          OperationStatus = "running"
	OperationCompleted        OperationStatus = "completed"
	OperationBlocked          OperationStatus = "blocked"
	OperationRequiresApproval OperationStatus = "requires_approval"
	OperationFailed           OperationStatus = "failed"
	OperationCancelled        OperationStatus = "cancelled"
)

// Operation is the durable, user-visible result of a requested v1 action.
// It intentionally stores a normalized outcome rather than provider-native
// diagnostics, credentials, or local host paths.
type Operation struct {
	ID          string          `json:"id"`
	EntityID    string          `json:"entityId"`
	Kind        string          `json:"kind"`
	Subject     string          `json:"subject"`
	Status      OperationStatus `json:"status"`
	Message     string          `json:"message,omitempty"`
	Result      map[string]any  `json:"result,omitempty"`
	CreatedAt   time.Time       `json:"createdAt"`
	UpdatedAt   time.Time       `json:"updatedAt"`
	CompletedAt *time.Time      `json:"completedAt,omitempty"`
}

type Entity struct {
	ID                string       `json:"id"`
	DisplayName       string       `json:"displayName"`
	CoordinatorNodeID string       `json:"coordinatorNodeId,omitempty"`
	Status            EntityStatus `json:"status"`
	CreatedAt         time.Time    `json:"createdAt"`
	UpdatedAt         time.Time    `json:"updatedAt"`
}

type EntityInput struct {
	ID                string `json:"id"`
	DisplayName       string `json:"displayName"`
	CoordinatorNodeID string `json:"coordinatorNodeId,omitempty"`
}

// Profile is the person-facing subject whose digital life is monitored inside
// an Entity. It deliberately does not represent a peer or a provider account.
type Profile struct {
	ID          string    `json:"id"`
	EntityID    string    `json:"entityId"`
	DisplayName string    `json:"displayName"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// ProfileIdentity is a managing principal, such as a person, recovery
// principal, or delegate. It is distinct from LocalNodeIdentity, which is
// exclusively a peer signing key.
type ProfileIdentity struct {
	ID        string              `json:"id"`
	EntityID  string              `json:"entityId"`
	Kind      ProfileIdentityKind `json:"kind"`
	Label     string              `json:"label"`
	Status    string              `json:"status"`
	CreatedAt time.Time           `json:"createdAt"`
	UpdatedAt time.Time           `json:"updatedAt"`
}

type ProfileIdentityMembership struct {
	ProfileID  string              `json:"profileId"`
	IdentityID string              `json:"identityId"`
	Role       ProfileIdentityRole `json:"role"`
	CreatedAt  time.Time           `json:"createdAt"`
}

type ProfileInput struct {
	ID          string `json:"id,omitempty"`
	DisplayName string `json:"displayName"`
}

type ProfileIdentityInput struct {
	ID    string              `json:"id,omitempty"`
	Kind  ProfileIdentityKind `json:"kind,omitempty"`
	Label string              `json:"label,omitempty"`
}

// EntitySecurityInput supplies recovery material only while establishing an
// Entity. Leaving RecoveryPhrase empty creates a new Xallet recovery phrase;
// supplying one restores the deterministic Entity it owns. Neither field is
// persisted or returned after setup.
type EntitySecurityInput struct {
	RecoveryPhrase     string `json:"recoveryPhrase,omitempty"`
	RecoveryPassphrase string `json:"recoveryPassphrase,omitempty"`
}

// EntitySecurity exposes recovery readiness without exposing an Entity's
// recovery phrase, passphrase, seed, or derived private keys.
type EntitySecurity struct {
	SeedConfigured          bool      `json:"seedConfigured"`
	RecoveryKitAvailable    bool      `json:"recoveryKitAvailable"`
	SeedFormat              string    `json:"seedFormat,omitempty"`
	EntityFingerprint       string    `json:"entityFingerprint,omitempty"`
	LegacyRecoveryAvailable bool      `json:"legacyRecoveryAvailable,omitempty"`
	UpdatedAt               time.Time `json:"updatedAt,omitempty"`
}

// EntityRecoverySeed is returned once—when Xallet creates a new Entity—so the
// client can make the user back it up. The phrase is never persisted by the
// control plane and is never returned by ordinary reads.
type EntityRecoverySeed struct {
	Schema      string `json:"schema"`
	Phrase      string `json:"phrase"`
	WordCount   int    `json:"wordCount"`
	Fingerprint string `json:"fingerprint"`
}

// EntityRecoveryDescriptor is a non-secret, portable companion to a recovery
// phrase. It identifies the Xallet seed format and public Entity material; it
// does not make recovery possible on its own.
type EntityRecoveryDescriptor struct {
	Schema          string    `json:"schema"`
	EntityID        string    `json:"entityId"`
	ProfileID       string    `json:"profileId"`
	IdentityID      string    `json:"identityId"`
	SeedFormat      string    `json:"seedFormat"`
	Derivation      string    `json:"derivation"`
	EntityPublicKey string    `json:"entityPublicKey"`
	OwnerPublicKey  string    `json:"ownerPublicKey"`
	Fingerprint     string    `json:"fingerprint"`
	CreatedAt       time.Time `json:"createdAt"`
}

// EntityRecoveryBundle is an opaque, passphrase-encrypted portable file. A
// client may offer it for download, but must not inspect or log its cipher text.
type EntityRecoveryBundle struct {
	Schema    string    `json:"schema"`
	EntityID  string    `json:"entityId"`
	CreatedAt time.Time `json:"createdAt"`
	KDF       struct {
		Algorithm  string `json:"algorithm"`
		Iterations int    `json:"iterations"`
		Salt       string `json:"salt"`
	} `json:"kdf"`
	Cipher struct {
		Algorithm  string `json:"algorithm"`
		Nonce      string `json:"nonce"`
		Ciphertext string `json:"ciphertext"`
	} `json:"cipher"`
}

// EntityComputerRegistration reports the immediate local Computer observation
// that follows Entity establishment. A deferred result never rolls back the
// Entity; the daemon will retry through its normal inventory monitor.
type EntityComputerRegistration struct {
	Status     string `json:"status,omitempty"`
	ComputerID string `json:"computerId,omitempty"`
	Message    string `json:"message,omitempty"`
}

type ProfileSetupInput struct {
	Profile  ProfileInput         `json:"profile"`
	Identity ProfileIdentityInput `json:"identity"`
	Security EntitySecurityInput  `json:"security,omitempty"`
}

type ProfileSetup struct {
	Entity               Entity                     `json:"entity"`
	Profile              Profile                    `json:"profile"`
	Identity             ProfileIdentity            `json:"identity"`
	Role                 ProfileIdentityMembership  `json:"membership"`
	Security             EntitySecurity             `json:"security"`
	RecoverySeed         *EntityRecoverySeed        `json:"recoverySeed,omitempty"`
	RecoveryDescriptor   *EntityRecoveryDescriptor  `json:"recoveryDescriptor,omitempty"`
	RecoveryBundle       *EntityRecoveryBundle      `json:"recoveryBundle,omitempty"`
	ComputerRegistration EntityComputerRegistration `json:"computerRegistration,omitempty"`
}

type AccountLink struct {
	ID                string            `json:"id"`
	EntityID          string            `json:"entityId"`
	AdapterID         string            `json:"adapterId"`
	Provider          string            `json:"provider"`
	ProviderAccountID string            `json:"providerAccountId"`
	Label             string            `json:"label"`
	Status            AccountLinkStatus `json:"status"`
	Metadata          map[string]any    `json:"metadata,omitempty"`
	CreatedAt         time.Time         `json:"createdAt"`
	UpdatedAt         time.Time         `json:"updatedAt"`
}

type AccountLinkInput struct {
	ID                string            `json:"id,omitempty"`
	AdapterID         string            `json:"adapterId"`
	Provider          string            `json:"provider"`
	ProviderAccountID string            `json:"providerAccountId"`
	Label             string            `json:"label"`
	Status            AccountLinkStatus `json:"status,omitempty"`
	Metadata          map[string]any    `json:"metadata,omitempty"`
}

type AccountBinding struct {
	ID                string               `json:"id"`
	EntityID          string               `json:"entityId"`
	AccountLinkID     string               `json:"accountLinkId"`
	NodeID            string               `json:"nodeId"`
	AdapterID         string               `json:"adapterId"`
	ProviderAccountID string               `json:"providerAccountId"`
	SessionRef        string               `json:"sessionRef"`
	Capabilities      []string             `json:"capabilities"`
	Status            AccountBindingStatus `json:"status"`
	Priority          int                  `json:"priority"`
	Metadata          map[string]any       `json:"metadata,omitempty"`
	LastSeen          time.Time            `json:"lastSeen"`
	CreatedAt         time.Time            `json:"createdAt"`
	UpdatedAt         time.Time            `json:"updatedAt"`
}

type AccountBindingInput struct {
	ID                string               `json:"id,omitempty"`
	NodeID            string               `json:"nodeId"`
	AdapterID         string               `json:"adapterId"`
	ProviderAccountID string               `json:"providerAccountId,omitempty"`
	SessionRef        string               `json:"sessionRef,omitempty"`
	Capabilities      []string             `json:"capabilities"`
	Status            AccountBindingStatus `json:"status,omitempty"`
	Priority          int                  `json:"priority,omitempty"`
	Metadata          map[string]any       `json:"metadata,omitempty"`
}

type NodeEndpoint struct {
	ID             string     `json:"id"`
	NodeID         string     `json:"nodeId"`
	Capability     string     `json:"capability"`
	URL            string     `json:"url"`
	Enabled        bool       `json:"enabled"`
	LastStatusCode int        `json:"lastStatusCode,omitempty"`
	LastError      string     `json:"lastError,omitempty"`
	LastAttemptAt  *time.Time `json:"lastAttemptAt,omitempty"`
	CreatedAt      time.Time  `json:"createdAt"`
	UpdatedAt      time.Time  `json:"updatedAt"`
}

type NodeEndpointInput struct {
	ID         string `json:"id,omitempty"`
	Capability string `json:"capability"`
	URL        string `json:"url"`
	Enabled    *bool  `json:"enabled,omitempty"`
}

type Grant struct {
	ID            string         `json:"id"`
	EntityID      string         `json:"entityId"`
	Name          string         `json:"name"`
	AccountLinkID string         `json:"accountLinkId"`
	EventTypes    []string       `json:"eventTypes"`
	AllowedFields []string       `json:"allowedFields"`
	Approval      ApprovalPolicy `json:"approval"`
	Enabled       bool           `json:"enabled"`
	CreatedAt     time.Time      `json:"createdAt"`
	UpdatedAt     time.Time      `json:"updatedAt"`
}

type GrantInput struct {
	ID            string         `json:"id,omitempty"`
	Name          string         `json:"name"`
	AccountLinkID string         `json:"accountLinkId"`
	EventTypes    []string       `json:"eventTypes"`
	AllowedFields []string       `json:"allowedFields"`
	Approval      ApprovalPolicy `json:"approval"`
	Enabled       *bool          `json:"enabled,omitempty"`
}

type Route struct {
	ID               string        `json:"id"`
	EntityID         string        `json:"entityId"`
	Name             string        `json:"name"`
	AccountLinkID    string        `json:"accountLinkId"`
	EventType        string        `json:"eventType,omitempty"`
	GrantID          string        `json:"grantId"`
	TargetCapability string        `json:"targetCapability"`
	TargetPlacement  NodePlacement `json:"targetPlacement,omitempty"`
	PreferredNodeID  string        `json:"preferredNodeId,omitempty"`
	Enabled          bool          `json:"enabled"`
	CreatedAt        time.Time     `json:"createdAt"`
	UpdatedAt        time.Time     `json:"updatedAt"`
}

type RouteInput struct {
	ID               string        `json:"id,omitempty"`
	Name             string        `json:"name"`
	AccountLinkID    string        `json:"accountLinkId"`
	EventType        string        `json:"eventType,omitempty"`
	GrantID          string        `json:"grantId"`
	TargetCapability string        `json:"targetCapability"`
	TargetPlacement  NodePlacement `json:"targetPlacement,omitempty"`
	PreferredNodeID  string        `json:"preferredNodeId,omitempty"`
	Enabled          *bool         `json:"enabled,omitempty"`
}

type Delivery struct {
	ID               string          `json:"id"`
	EntityID         string          `json:"entityId"`
	EventID          string          `json:"eventId"`
	ContentID        string          `json:"contentId"`
	RouteID          string          `json:"routeId"`
	GrantID          string          `json:"grantId"`
	TargetCapability string          `json:"targetCapability"`
	SelectedNodeID   string          `json:"selectedNodeId,omitempty"`
	EndpointID       string          `json:"endpointId,omitempty"`
	Status           DeliveryStatus  `json:"status"`
	Envelope         json.RawMessage `json:"envelope"`
	IdempotencyKey   string          `json:"idempotencyKey"`
	AttemptCount     int             `json:"attemptCount"`
	NextAttemptAt    *time.Time      `json:"nextAttemptAt,omitempty"`
	LastStatusCode   int             `json:"lastStatusCode,omitempty"`
	LastError        string          `json:"lastError,omitempty"`
	ApprovedAt       *time.Time      `json:"approvedAt,omitempty"`
	RejectedAt       *time.Time      `json:"rejectedAt,omitempty"`
	DeliveredAt      *time.Time      `json:"deliveredAt,omitempty"`
	CreatedAt        time.Time       `json:"createdAt"`
	UpdatedAt        time.Time       `json:"updatedAt"`
}

type AuditEntry struct {
	ID         string         `json:"id"`
	EntityID   string         `json:"entityId"`
	Kind       string         `json:"kind"`
	ResourceID string         `json:"resourceId,omitempty"`
	Details    map[string]any `json:"details,omitempty"`
	OccurredAt time.Time      `json:"occurredAt"`
}

type QuarantinedEvent struct {
	Event      ChannelEvent `json:"event"`
	Reason     string       `json:"reason"`
	CreatedAt  time.Time    `json:"createdAt"`
	ResolvedAt *time.Time   `json:"resolvedAt,omitempty"`
}

type CanonicalEvent struct {
	ContentID        string         `json:"contentId"`
	EntityID         string         `json:"entityId"`
	AccountLinkID    string         `json:"accountLinkId"`
	Identity         map[string]any `json:"identity"`
	Event            ChannelEvent   `json:"event"`
	IdentityStrength string         `json:"identityStrength"`
	FirstObservedAt  time.Time      `json:"firstObservedAt"`
}

type EventObservation struct {
	ID              string       `json:"id"`
	ContentID       string       `json:"contentId"`
	BindingID       string       `json:"bindingId,omitempty"`
	NodeID          string       `json:"nodeId,omitempty"`
	AdapterID       string       `json:"adapterId"`
	ProviderEventID string       `json:"providerEventId,omitempty"`
	PayloadCID      string       `json:"payloadCid"`
	Event           ChannelEvent `json:"event"`
	ObservedAt      time.Time    `json:"observedAt"`
}

type DeliveryEnvelope struct {
	Version    string         `json:"version"`
	DeliveryID string         `json:"deliveryId"`
	EntityID   string         `json:"entityId"`
	EventID    string         `json:"eventId"`
	ContentID  string         `json:"contentId"`
	RouteID    string         `json:"routeId"`
	Capability string         `json:"capability"`
	Payload    map[string]any `json:"payload"`
	CreatedAt  time.Time      `json:"createdAt"`
}

type ReplicationEvent struct {
	ID           string          `json:"id"`
	Cursor       int64           `json:"cursor"`
	OriginNodeID string          `json:"originNodeId"`
	EntityID     string          `json:"entityId"`
	Kind         string          `json:"kind"`
	ResourceID   string          `json:"resourceId"`
	Body         json.RawMessage `json:"body"`
	OccurredAt   time.Time       `json:"occurredAt"`
}

type ReplicationBatchInput struct {
	SourceNodeID string             `json:"sourceNodeId"`
	Events       []ReplicationEvent `json:"events"`
	Signature    string             `json:"signature"`
}

type ReplicationBatchResult struct {
	Applied    []string `json:"applied"`
	Duplicates []string `json:"duplicates"`
	Ignored    []string `json:"ignored"`
	NextCursor int64    `json:"nextCursor"`
}

type ReplicationPeerState struct {
	NodeID     string     `json:"nodeId"`
	PullCursor int64      `json:"pullCursor"`
	PushCursor int64      `json:"pushCursor"`
	LastError  string     `json:"lastError,omitempty"`
	LastSyncAt *time.Time `json:"lastSyncAt,omitempty"`
}

type HostRuntimeInventory struct {
	Schema   string `json:"schema"`
	NodeID   string `json:"nodeId"`
	EntityID string `json:"entityId"`
	// Computer describes privacy-safe facts observed from the node itself.
	// It does not contain host names, addresses, browser profiles, cookies, or
	// any other account/session material. Node identity and declared
	// capabilities remain separate from this current observation.
	Computer      Computer                  `json:"computer"`
	Engines       []EngineInventory         `json:"engines"`
	Packages      []HostRuntimePackage      `json:"packages"`
	Workers       []HostRuntimeWorker       `json:"workers"`
	Containers    []HostRuntimeContainer    `json:"containers"`
	Relations     []HostRuntimeRelation     `json:"relations"`
	Installations []HostRuntimeInstallation `json:"installationObservations,omitempty"`
	// Deprecated internal aliases retained while the Package-role inventory is
	// assembled by older observers and tests. They are never part of the
	// public Computer JSON contract.
	Managers     []HostRuntimeManager `json:"-"`
	Layers       []HostRuntimeLayer   `json:"-"`
	Objects      []HostRuntimeObject  `json:"-"`
	DisplayProbe HostRuntimeDisplay   `json:"displayProbe"`
	ObservedAt   time.Time            `json:"observedAt"`
}

// Computer is the observed execution environment of a node. It is
// deliberately narrower than a device fingerprint: it captures only the
// facts Xallet needs for safe runtime placement and capability selection.
// Browser entries report installed browser runtimes, not browser profiles or
// extension sessions. A connected browser context remains an explicit link
// capability and must be granted independently.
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
	Installations       []HostRuntimeInstallation  `json:"installationObservations,omitempty"`
	Managers            []HostRuntimeManager       `json:"-"`
	Layers              []HostRuntimeLayer         `json:"-"`
	Objects             []HostRuntimeObject        `json:"-"`
	// OCIResourceObservation describes the completeness of the most recent
	// read-only OCI Container, Network, and Volume enumeration. It is separate
	// from Computer inventory freshness: telemetry cannot make engine or Package
	// state fresh.
	OCIResourceObservation ComputerOCIResourceObservation `json:"ociResourceObservation,omitempty"`
	Relations              []HostRuntimeRelation          `json:"relations,omitempty"`
	DisplayProbe           HostRuntimeDisplay             `json:"displayProbe,omitempty"`
	Health                 ComputerHealth                 `json:"health"`
	// GuestComputers are virtualized execution environments owned by this
	// Computer. They intentionally contain no guest network address, account,
	// or disk path. A guest's own Xallet host inventory remains authoritative
	// for its Packages once it is paired.
	GuestComputers []ComputerGuest `json:"guestComputers,omitempty"`
	// BrowserContexts are consented, paired browser-link attachments. Unlike
	// Browsers, these say that an Xallet browser capability is currently being
	// reported by a trusted link node; they never identify a browser profile.
	BrowserContexts []ComputerBrowserContext `json:"browserContexts,omitempty"`
	ObservedAt      time.Time                `json:"observedAt"`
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

// ComputerBrowserContext is a paired link-node attachment to a host
// environment. Its capabilities are an observed subset of the link node's
// declared browser capabilities, so an event cannot grant new authority.
type ComputerBrowserContext struct {
	ID             string    `json:"id"`
	ComputerNodeID string    `json:"computerNodeId"`
	Browser        string    `json:"browser"`
	PackageID      string    `json:"packageId"`
	ManagerID      string    `json:"managerId,omitempty"`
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
	VirtualizerManagerID string    `json:"virtualizerManagerId,omitempty"`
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
	Schema string `json:"schema"`
	ID     string `json:"id"`
	Name   string `json:"name,omitempty"`
	// Kind, ManagerID, and ManagerType are transitional fields used by the
	// legacy internal observers while they migrate to Roles and PackageID.
	Kind         string        `json:"-"`
	ManagerID    string        `json:"-"`
	ManagerType  string        `json:"-"`
	Roles        []PackageRole `json:"roles"`
	SourceKind   string        `json:"sourceKind,omitempty"` // package, image, engine, virtualization, system
	Version      string        `json:"version,omitempty"`
	InstalledBy  string        `json:"installedBy,omitempty"`
	RuntimeID    EngineID      `json:"runtimeId,omitempty"`
	Capabilities []string      `json:"capabilities,omitempty"`
	Ownership    string        `json:"ownership,omitempty"`
	Status       string        `json:"status,omitempty"`
	ObservedAt   time.Time     `json:"observedAt"`
}

// Transitional aliases. Product-facing inventory uses HostRuntimePackage
// with explicit PackageRole values; these names keep older internal code
// compiling while each observer is migrated.
type HostRuntimeManager = HostRuntimePackage
type HostRuntimeLayer = HostRuntimePackage

const (
	HostRuntimeKindLayer       = "layer"
	HostRuntimeKindManager     = "manager"
	HostRuntimeKindVirtualizer = "virtualizer"
	HostRuntimeKindContainer   = "container"
	HostRuntimeKindNetwork     = "network"
	HostRuntimeKindVolume      = "volume"
)

// HostRuntimeObject is the legacy read-only resource observation shape. New
// inventory writers normalize these facts into Containers, Workers, and
// Relations; it remains an internal bridge for existing observers/tests.
type HostRuntimeObject struct {
	Schema         string    `json:"schema"`
	ID             string    `json:"id"`
	Kind           string    `json:"kind"`
	Name           string    `json:"name,omitempty"`
	PID            int       `json:"pid,omitempty"`
	ParentID       string    `json:"parentId,omitempty"`
	ManagerID      string    `json:"managerId,omitempty"`
	PackageID      string    `json:"packageId,omitempty"`
	LayerID        string    `json:"layerId,omitempty"`
	RuntimeID      EngineID  `json:"runtimeId,omitempty"`
	Status         string    `json:"status,omitempty"`
	Health         string    `json:"health,omitempty"`
	Source         string    `json:"source,omitempty"`
	Ownership      string    `json:"ownership"`
	CPUPercent     float64   `json:"cpuPercent,omitempty"`
	MemoryBytes    uint64    `json:"memoryBytes,omitempty"`
	CPUObserved    bool      `json:"cpuObserved,omitempty"`
	MemoryObserved bool      `json:"memoryObserved,omitempty"`
	ObservedAt     time.Time `json:"observedAt"`
}

// HostRuntimeWorker is a live instance of a Worker Package. It describes
// active work, never installed software. Process names and executable paths
// remain local and are not included in the entity graph.
type HostRuntimeWorker struct {
	Schema         string    `json:"schema"`
	ID             string    `json:"id"`
	PackageID      string    `json:"packageId"`
	ContainerID    string    `json:"containerId,omitempty"`
	ManagerID      string    `json:"managerId,omitempty"`
	PID            int       `json:"pid,omitempty"`
	Status         string    `json:"status"`
	Health         string    `json:"health,omitempty"`
	Ownership      string    `json:"ownership"`
	CPUPercent     float64   `json:"cpuPercent,omitempty"`
	MemoryBytes    uint64    `json:"memoryBytes,omitempty"`
	CPUObserved    bool      `json:"cpuObserved,omitempty"`
	MemoryObserved bool      `json:"memoryObserved,omitempty"`
	ObservedAt     time.Time `json:"observedAt"`
}

// HostRuntimeContainer is an isolation boundary created and supervised by a
// Manager Package. It is not a software role and may contain zero or more
// Worker instances.
type HostRuntimeContainer struct {
	Schema         string    `json:"schema"`
	ID             string    `json:"id"`
	ManagerID      string    `json:"managerId"`
	RuntimeID      EngineID  `json:"runtimeId,omitempty"`
	Status         string    `json:"status"`
	Health         string    `json:"health,omitempty"`
	Ownership      string    `json:"ownership"`
	CPUPercent     float64   `json:"cpuPercent,omitempty"`
	MemoryBytes    uint64    `json:"memoryBytes,omitempty"`
	CPUObserved    bool      `json:"cpuObserved,omitempty"`
	MemoryObserved bool      `json:"memoryObserved,omitempty"`
	ObservedAt     time.Time `json:"observedAt"`
}

type HostRuntimeRelation struct {
	Schema     string    `json:"schema"`
	From       string    `json:"from"`
	To         string    `json:"to"`
	Kind       string    `json:"kind"`
	Evidence   []string  `json:"evidence,omitempty"`
	Confidence string    `json:"confidence,omitempty"`
	ObservedAt time.Time `json:"observedAt"`
}

type HostRuntimeInstallation struct {
	Schema     string    `json:"schema"`
	ID         string    `json:"id"`
	PackageID  string    `json:"packageId"`
	ManagerID  string    `json:"managerId,omitempty"`
	Name       string    `json:"name"`
	Version    string    `json:"version,omitempty"`
	Status     string    `json:"status"`
	ObservedAt time.Time `json:"observedAt"`
}

func packageHasRole(pkg HostRuntimePackage, role PackageRole) bool {
	for _, candidate := range pkg.Roles {
		if candidate == role {
			return true
		}
	}
	return pkg.ManagerType == string(role) || pkg.Kind == string(role)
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

// LoadPlacementCandidate is a privacy-safe explanation of one Computer's
// suitability for an OCI Load. It never exposes engine sockets, native object
// IDs, paths, or raw probe output.
type LoadPlacementCandidate struct {
	ComputerNodeID string   `json:"computerNodeId"`
	EngineID       EngineID `json:"engineId,omitempty"`
	Eligible       bool     `json:"eligible"`
	Reason         string   `json:"reason"`
}

// LoadPlacementAssessment lets an operator inspect placement before changing
// durable placement state. It makes "why is this Load blocked?" answerable
// from the same Computer inventory the planner will use.
type LoadPlacementAssessment struct {
	LoadID        string                   `json:"loadId"`
	Candidates    []LoadPlacementCandidate `json:"candidates"`
	Selected      *LoadPlacementCandidate  `json:"selected,omitempty"`
	CheckedAt     time.Time                `json:"checkedAt"`
	BlockedReason string                   `json:"blockedReason,omitempty"`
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

type LoadGrant struct {
	ID           string         `json:"id"`
	EntityID     string         `json:"entityId"`
	Name         string         `json:"name"`
	ServiceID    string         `json:"serviceId"`
	LoadID       string         `json:"loadId,omitempty"`
	PocketID     string         `json:"pocketId,omitempty"`
	TargetNodeID string         `json:"targetNodeId,omitempty"`
	Actions      []string       `json:"actions"`
	Approval     ApprovalPolicy `json:"approval"`
	Enabled      bool           `json:"enabled"`
	CreatedAt    time.Time      `json:"createdAt"`
	UpdatedAt    time.Time      `json:"updatedAt"`
}

type LoadGrantInput struct {
	ID           string         `json:"id,omitempty"`
	Name         string         `json:"name"`
	ServiceID    string         `json:"serviceId"`
	LoadID       string         `json:"loadId,omitempty"`
	PocketID     string         `json:"pocketId,omitempty"`
	TargetNodeID string         `json:"targetNodeId,omitempty"`
	Actions      []string       `json:"actions"`
	Approval     ApprovalPolicy `json:"approval"`
	Enabled      *bool          `json:"enabled,omitempty"`
}

// Pocket grants are the canonical names. Load grant names remain as
// compatibility aliases for existing clients and persisted control-plane
// records.
type PocketGrant = LoadGrant
type PocketGrantInput = LoadGrantInput

type LoadApprovalStatus string

const (
	LoadApprovalPending  LoadApprovalStatus = "pending"
	LoadApprovalApproved LoadApprovalStatus = "approved"
	LoadApprovalRejected LoadApprovalStatus = "rejected"
)

type LoadApproval struct {
	ID                string             `json:"id"`
	EntityID          string             `json:"entityId"`
	GrantID           string             `json:"grantId"`
	LoadID            string             `json:"loadId"`
	PocketID          string             `json:"pocketId,omitempty"`
	ServiceID         string             `json:"serviceId"`
	TargetNodeID      string             `json:"targetNodeId"`
	PlacementRevision int                `json:"placementRevision"`
	Action            string             `json:"action"`
	Status            LoadApprovalStatus `json:"status"`
	RequestedByNodeID string             `json:"requestedByNodeId"`
	ApprovedByNodeID  string             `json:"approvedByNodeId,omitempty"`
	CreatedAt         time.Time          `json:"createdAt"`
	UpdatedAt         time.Time          `json:"updatedAt"`
}

type PocketApproval = LoadApproval

type LoadObservation struct {
	LoadID            string               `json:"loadId"`
	PocketID          string               `json:"pocketId,omitempty"`
	ItemID            string               `json:"itemId,omitempty"`
	Kind              PocketItemKind       `json:"kind,omitempty"`
	ServiceID         string               `json:"serviceId"`
	EntityID          string               `json:"entityId"`
	NodeID            string               `json:"nodeId"`
	PlacementRevision int                  `json:"placementRevision"`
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

// RouteLease is the entity-visible reservation for a Pocket route. The
// selected host owns the provider listener and renews this record while the
// route is live; peers use it to distinguish a current endpoint publication
// from a stale route observation.
type RouteLeaseStatus string

const (
	RouteLeaseActive   RouteLeaseStatus = "active"
	RouteLeaseReleased RouteLeaseStatus = "released"
	RouteLeaseExpired  RouteLeaseStatus = "expired"
)

type RouteLease struct {
	ID           string `json:"id"`
	EntityID     string `json:"entityId"`
	PocketID     string `json:"pocketId"`
	RouteKey     string `json:"routeKey"`
	SourceNodeID string `json:"sourceNodeId"`
	TargetNodeID string `json:"targetNodeId"`
	Network      string `json:"network,omitempty"`
	FromService  string `json:"fromService"`
	ToService    string `json:"toService"`
	Endpoint     string `json:"endpoint"`
	// Hostname is the portable XNI service name (for example api.pocket.xt).
	// It is route intent, not a Computer address; the serving Computer and
	// gateway port remain separate lease fields.
	Hostname     string           `json:"hostname,omitempty"`
	Protocol     string           `json:"protocol"`
	Visibility   string           `json:"visibility,omitempty"`
	GatewayPort  int              `json:"gatewayPort,omitempty"`
	BackendPorts []int            `json:"backendPorts,omitempty"`
	Revision     int              `json:"revision"`
	Status       RouteLeaseStatus `json:"status"`
	ExpiresAt    time.Time        `json:"expiresAt"`
	CreatedAt    time.Time        `json:"createdAt"`
	UpdatedAt    time.Time        `json:"updatedAt"`
}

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

type RemoteLoadCommandRecord struct {
	ID                string     `json:"id"`
	SourceNodeID      string     `json:"sourceNodeId"`
	TargetNodeID      string     `json:"targetNodeId"`
	LoadID            string     `json:"loadId"`
	PocketID          string     `json:"pocketId,omitempty"`
	GuestComputerID   string     `json:"guestComputerId,omitempty"`
	ServiceID         string     `json:"serviceId"`
	EngineID          EngineID   `json:"engineId"`
	PlacementRevision int        `json:"placementRevision"`
	DesiredStatus     LoadStatus `json:"desiredStatus"`
	ApprovalID        string     `json:"approvalId,omitempty"`
	IdempotencyKey    string     `json:"idempotencyKey"`
	Status            string     `json:"status"`
	AcceptedAt        time.Time  `json:"acceptedAt"`
}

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
