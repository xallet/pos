package httpinterface

import (
	"encoding/json"
	"time"
)

// V1Status describes whether this local runtime is only observing its
// Computer or is attached to an Entity and able to apply control intent.
type V1Status struct {
	Ownership      string    `json:"ownership"`
	Mode           string    `json:"mode"`
	ComputerID     string    `json:"computerId"`
	EntityID       string    `json:"entityId,omitempty"`
	ObservedAt     time.Time `json:"observedAt,omitempty"`
	AllowedActions []string  `json:"allowedActions"`
}

// These are public HTTP projections, not kernel records. They intentionally
// use wire-level strings for roles and trust so the Interface Package does not
// depend on runtime or kernel implementation types.
type V1Connection struct {
	ID           string    `json:"id"`
	Kind         string    `json:"kind"`
	Name         string    `json:"name"`
	Status       string    `json:"status"`
	Provider     string    `json:"provider,omitempty"`
	ComputerID   string    `json:"computerId,omitempty"`
	Capabilities []string  `json:"capabilities,omitempty"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// V1ConnectionInput is the public request shape for creating or updating an
// account connection. Status and metadata stay wire-level values so the
// Interface Package does not depend on kernel enums.
type V1ConnectionInput struct {
	Kind              string         `json:"kind"`
	AdapterID         string         `json:"adapterId,omitempty"`
	Provider          string         `json:"provider,omitempty"`
	ProviderAccountID string         `json:"providerAccountId,omitempty"`
	Name              string         `json:"name,omitempty"`
	Status            string         `json:"status,omitempty"`
	Metadata          map[string]any `json:"metadata,omitempty"`
}

type V1Permission struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Name      string    `json:"name"`
	Status    string    `json:"status"`
	Subject   string    `json:"subject,omitempty"`
	Actions   []string  `json:"actions,omitempty"`
	Approval  string    `json:"approval,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// V1PermissionInput is the public request shape for permission policy CRUD.
// Enabled may establish initial state during creation; subsequent lifecycle
// changes use durable permission actions. Approval values remain wire-level
// strings at the Interface boundary.
type V1PermissionInput struct {
	Kind          string   `json:"kind"`
	Name          string   `json:"name"`
	AccountLinkID string   `json:"accountLinkId,omitempty"`
	EventTypes    []string `json:"eventTypes,omitempty"`
	AllowedFields []string `json:"allowedFields,omitempty"`
	ServiceID     string   `json:"serviceId,omitempty"`
	LoadID        string   `json:"loadId,omitempty"`
	PocketID      string   `json:"pocketId,omitempty"`
	Actions       []string `json:"actions,omitempty"`
	Approval      string   `json:"approval,omitempty"`
	Enabled       *bool    `json:"enabled,omitempty"`
}

// V1ActionInput is the public envelope for an asynchronous interface action.
// The nested input remains opaque to this generic action contract and is
// interpreted only by the selected host capability.
type V1ActionInput struct {
	Action string          `json:"action"`
	Input  json.RawMessage `json:"input,omitempty"`
}

// V1Entity, V1Profile, and the related setup models are public HTTP
// projections. They intentionally do not alias kernel records so an Entity
// Interface Package can evolve its wire contract without importing host
// persistence or security implementation types.
type V1Entity struct {
	ID                string    `json:"id"`
	DisplayName       string    `json:"displayName"`
	CoordinatorNodeID string    `json:"coordinatorNodeId,omitempty"`
	Status            string    `json:"status"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

type V1Profile struct {
	ID          string    `json:"id"`
	EntityID    string    `json:"entityId"`
	DisplayName string    `json:"displayName"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

type V1ProfileIdentity struct {
	ID        string    `json:"id"`
	EntityID  string    `json:"entityId"`
	Kind      string    `json:"kind"`
	Label     string    `json:"label"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type V1ProfileIdentityMembership struct {
	ProfileID  string    `json:"profileId"`
	IdentityID string    `json:"identityId"`
	Role       string    `json:"role"`
	CreatedAt  time.Time `json:"createdAt"`
}

type V1ProfileInput struct {
	ID          string `json:"id,omitempty"`
	DisplayName string `json:"displayName"`
}

type V1ProfileIdentityInput struct {
	ID    string `json:"id,omitempty"`
	Kind  string `json:"kind,omitempty"`
	Label string `json:"label,omitempty"`
}

type V1EntitySecurityInput struct {
	RecoveryPhrase     string `json:"recoveryPhrase,omitempty"`
	RecoveryPassphrase string `json:"recoveryPassphrase,omitempty"`
}

type V1EntitySecurity struct {
	SeedConfigured          bool      `json:"seedConfigured"`
	RecoveryKitAvailable    bool      `json:"recoveryKitAvailable"`
	SeedFormat              string    `json:"seedFormat,omitempty"`
	EntityFingerprint       string    `json:"entityFingerprint,omitempty"`
	LegacyRecoveryAvailable bool      `json:"legacyRecoveryAvailable,omitempty"`
	UpdatedAt               time.Time `json:"updatedAt,omitempty"`
}

type V1EntityRecoverySeed struct {
	Schema      string `json:"schema"`
	Phrase      string `json:"phrase"`
	WordCount   int    `json:"wordCount"`
	Fingerprint string `json:"fingerprint"`
}

type V1EntityRecoveryDescriptor struct {
	Schema          string                        `json:"schema"`
	EntityID        string                        `json:"entityId"`
	ProfileID       string                        `json:"profileId"`
	IdentityID      string                        `json:"identityId"`
	SeedFormat      string                        `json:"seedFormat"`
	Derivation      string                        `json:"derivation"`
	EntityPublicKey string                        `json:"entityPublicKey"`
	OwnerPublicKey  string                        `json:"ownerPublicKey"`
	Fingerprint     string                        `json:"fingerprint"`
	Coordinator     *V1EntityPeerAuthorityBinding `json:"coordinator,omitempty"`
	CreatedAt       time.Time                     `json:"createdAt"`
}

type V1EntityPeerAuthorityBinding struct {
	Schema    string    `json:"schema"`
	EntityID  string    `json:"entityId"`
	PeerID    string    `json:"peerId"`
	PeerRole  string    `json:"peerRole"`
	PublicKey string    `json:"publicKey"`
	IssuedAt  time.Time `json:"issuedAt"`
	Signature string    `json:"signature"`
}

type V1EntityRecoveryBundle struct {
	Schema    string           `json:"schema"`
	EntityID  string           `json:"entityId"`
	CreatedAt time.Time        `json:"createdAt"`
	KDF       V1RecoveryKDF    `json:"kdf"`
	Cipher    V1RecoveryCipher `json:"cipher"`
}

type V1RecoveryKDF struct {
	Algorithm  string `json:"algorithm"`
	Iterations int    `json:"iterations"`
	Salt       string `json:"salt"`
}

type V1RecoveryCipher struct {
	Algorithm  string `json:"algorithm"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

type V1ComputerRegistration struct {
	Status     string `json:"status,omitempty"`
	ComputerID string `json:"computerId,omitempty"`
	Message    string `json:"message,omitempty"`
}

type V1ProfileSetupInput struct {
	Profile  V1ProfileInput         `json:"profile"`
	Identity V1ProfileIdentityInput `json:"identity"`
	Security V1EntitySecurityInput  `json:"security,omitempty"`
}

type V1ProfileSetup struct {
	Entity               V1Entity                    `json:"entity"`
	Profile              V1Profile                   `json:"profile"`
	Identity             V1ProfileIdentity           `json:"identity"`
	Membership           V1ProfileIdentityMembership `json:"membership"`
	Security             V1EntitySecurity            `json:"security"`
	RecoverySeed         *V1EntityRecoverySeed       `json:"recoverySeed,omitempty"`
	RecoveryDescriptor   *V1EntityRecoveryDescriptor `json:"recoveryDescriptor,omitempty"`
	RecoveryBundle       *V1EntityRecoveryBundle     `json:"recoveryBundle,omitempty"`
	ComputerRegistration V1ComputerRegistration      `json:"computerRegistration,omitempty"`
}

type V1EntityRecoveryInput struct {
	Profile       V1ProfileInput         `json:"profile,omitempty"`
	Identity      V1ProfileIdentityInput `json:"identity,omitempty"`
	Security      V1EntitySecurityInput  `json:"security,omitempty"`
	Passphrase    string                 `json:"passphrase,omitempty"`
	IdentityLabel string                 `json:"identityLabel,omitempty"`
	Bundle        V1EntityRecoveryBundle `json:"bundle,omitempty"`
}

type V1EntitySecurityActionInput struct {
	Action     string          `json:"action"`
	IdentityID string          `json:"identityId,omitempty"`
	Label      string          `json:"label,omitempty"`
	CeremonyID string          `json:"ceremonyId,omitempty"`
	Response   json.RawMessage `json:"response,omitempty"`
	Passphrase string          `json:"passphrase,omitempty"`
}

type V1EntitySecurityView struct {
	Entity   V1EntitySecurity `json:"entity"`
	Identity struct {
		ID              string `json:"id"`
		PasskeyCount    int    `json:"passkeyCount"`
		PasskeyRequired bool   `json:"passkeyRequired"`
	} `json:"identity"`
	Passkey struct {
		RPID    string   `json:"rpId"`
		Origins []string `json:"origins"`
	} `json:"passkey"`
}

// V1EntityActionResult lets a security Interface Package choose the HTTP
// status and public payload for action variants whose response shapes differ
// (for example, a recovery descriptor versus a newly registered passkey).
// Status and Value are transport metadata and are not serialized directly.
type V1EntityActionResult struct {
	Status int `json:"-"`
	Value  any `json:"-"`
}

type V1IdentityPasskey struct {
	ID         string     `json:"id"`
	IdentityID string     `json:"identityId"`
	Label      string     `json:"label"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
}

type V1IdentitySession struct {
	Token      string    `json:"token"`
	IdentityID string    `json:"identityId"`
	ExpiresAt  time.Time `json:"expiresAt"`
}

// V1PocketInput is the public request envelope for Pocket mutations. The
// nested composition and Item schema remains an opaque JSON value here so a
// future Pocket Interface Package can evolve that schema without importing
// runtime implementation types into this HTTP package.
type V1PocketInput struct {
	ID          string            `json:"id,omitempty"`
	Name        string            `json:"name,omitempty"`
	Composition json.RawMessage   `json:"composition,omitempty"`
	Items       []json.RawMessage `json:"items"`
}

// V1Pocket is the public Pocket projection. Item and composition payloads are
// preserved as JSON values while the Interface Package owns the resource
// envelope and live status fields.
type V1Pocket struct {
	PocketID      string            `json:"pocketId"`
	Name          string            `json:"name,omitempty"`
	Composition   json.RawMessage   `json:"composition,omitempty"`
	Items         []json.RawMessage `json:"items"`
	Status        string            `json:"status,omitempty"`
	DesiredStatus string            `json:"desiredStatus,omitempty"`
	Message       string            `json:"message,omitempty"`
	Health        V1PocketHealth    `json:"health"`
	Loads         []V1Load          `json:"loads"`
}

// V1PocketHealth is the stable aggregate readiness projection for a Pocket.
// Per-Load observations remain available in the Pocket's Loads collection.
type V1PocketHealth struct {
	PocketID      string    `json:"pocketId"`
	Status        string    `json:"status"`
	DesiredItems  int       `json:"desiredItems"`
	ReadyItems    int       `json:"readyItems"`
	DegradedItems int       `json:"degradedItems"`
	FailedItems   int       `json:"failedItems"`
	Message       string    `json:"message,omitempty"`
	ObservedAt    time.Time `json:"observedAt,omitempty"`
}

// V1Load is the public projection of a live Load. Spec and observation remain
// JSON values because their provider-specific details are owned by the
// selected Manager, Builder, or Worker Package rather than the HTTP layer.
type V1Load struct {
	LoadID         string          `json:"loadId"`
	ID             string          `json:"id,omitempty"`
	ContainerID    string          `json:"containerId,omitempty"`
	PocketID       string          `json:"pocketId"`
	ItemID         string          `json:"itemId"`
	Kind           string          `json:"kind"`
	ServiceID      string          `json:"serviceId,omitempty"`
	Replica        int             `json:"replica,omitempty"`
	EngineID       string          `json:"engineId,omitempty"`
	EngineNativeID string          `json:"engineNativeId,omitempty"`
	NativeID       string          `json:"nativeId,omitempty"`
	Endpoint       string          `json:"endpoint,omitempty"`
	Status         string          `json:"status,omitempty"`
	LastError      string          `json:"lastError,omitempty"`
	Health         string          `json:"health,omitempty"`
	Healthy        bool            `json:"healthy,omitempty"`
	ObservedAt     time.Time       `json:"observedAt,omitempty"`
	CreatedAt      time.Time       `json:"createdAt,omitempty"`
	UpdatedAt      time.Time       `json:"updatedAt,omitempty"`
	Spec           json.RawMessage `json:"spec"`
	Observation    json.RawMessage `json:"observation"`
}

// V1WorkerCheckpoint is the public checkpoint projection used by a stateful
// Worker handoff. Checkpoint data remains a JSON value owned by the Worker
// Package.
type V1WorkerCheckpoint struct {
	Protocol    string          `json:"protocol"`
	Version     string          `json:"version"`
	WorkerID    string          `json:"workerId"`
	PackageID   string          `json:"packageId"`
	ContentType string          `json:"contentType"`
	Digest      string          `json:"digest"`
	Data        json.RawMessage `json:"data"`
}

// V1WorkerHandoff is the public durable projection for moving a Worker
// between trusted Nodes. It contains identity and lifecycle state, not a
// process, host path, credential, or provider-native payload.
type V1WorkerHandoff struct {
	PocketID       string              `json:"pocketId,omitempty"`
	ItemID         string              `json:"itemId,omitempty"`
	ApprovalID     string              `json:"approvalId,omitempty"`
	ID             string              `json:"id"`
	Protocol       string              `json:"protocol"`
	RequestID      string              `json:"requestId"`
	IdempotencyKey string              `json:"idempotencyKey"`
	WorkerID       string              `json:"workerId"`
	PackageID      string              `json:"packageId"`
	SourceNodeID   string              `json:"sourceNodeId"`
	TargetNodeID   string              `json:"targetNodeId"`
	Mode           string              `json:"mode"`
	Stage          string              `json:"stage"`
	TargetLoadID   string              `json:"targetLoadId,omitempty"`
	Reason         string              `json:"reason,omitempty"`
	Retryable      bool                `json:"retryable,omitempty"`
	Checkpoint     *V1WorkerCheckpoint `json:"checkpoint,omitempty"`
	CreatedAt      time.Time           `json:"createdAt"`
	UpdatedAt      time.Time           `json:"updatedAt"`
}

// V1ComputerHealth is the privacy-safe health summary of a Computer. It
// contains no process arguments, addresses, native IDs, or user data.
type V1ComputerHealth struct {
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

type V1ComputerLoadSummary struct {
	ObservedLoadCount         int `json:"observedLoadCount,omitempty"`
	CurrentPlacementLoadCount int `json:"currentPlacementLoadCount,omitempty"`
	UnplannedLoadCount        int `json:"unplannedLoadCount,omitempty"`
	HistoricalLoadCount       int `json:"historicalLoadCount,omitempty"`
	FreshLoadCount            int `json:"freshLoadCount,omitempty"`
	StaleLoadCount            int `json:"staleLoadCount,omitempty"`
	DesiredRunningCount       int `json:"desiredRunningCount,omitempty"`
	RunningCount              int `json:"runningCount,omitempty"`
	StartingCount             int `json:"startingCount,omitempty"`
	BlockedCount              int `json:"blockedCount,omitempty"`
	FailedCount               int `json:"failedCount,omitempty"`
	UnhealthyCount            int `json:"unhealthyCount,omitempty"`
}

// V1ComputerMonitorEntry is the compact operator view of one host Computer.
// A Computer without fresh inventory remains visible with unknown health.
type V1ComputerMonitorEntry struct {
	NodeID                    string                `json:"nodeId"`
	Platform                  string                `json:"platform,omitempty"`
	Ownership                 string                `json:"ownership"`
	Placement                 string                `json:"placement"`
	TrustLevel                string                `json:"trustLevel,omitempty"`
	LastSeen                  time.Time             `json:"lastSeen,omitempty"`
	ObservedAt                time.Time             `json:"observedAt,omitempty"`
	Health                    V1ComputerHealth      `json:"health"`
	Loads                     V1ComputerLoadSummary `json:"loads"`
	PackageCount              int                   `json:"packageCount,omitempty"`
	ManagerPackageCount       int                   `json:"managerPackageCount,omitempty"`
	BuilderPackageCount       int                   `json:"builderPackageCount,omitempty"`
	LinkContextCount          int                   `json:"linkContextCount,omitempty"`
	AvailableLinkContextCount int                   `json:"availableLinkContextCount,omitempty"`
	GuestComputerCount        int                   `json:"guestComputerCount,omitempty"`
	RunningGuestComputerCount int                   `json:"runningGuestComputerCount,omitempty"`
}

// V1ComputerDetail is the complete privacy-safe Computer hierarchy. Packages
// own their live Worker instances, Manager-created Containers, and installation
// evidence. Packets are the separate non-software branch.
type V1ComputerDetail struct {
	V1ComputerMonitorEntry
	Packages  []V1ComputerPackage  `json:"packages"`
	Packets   V1ComputerPackets    `json:"packets"`
	Relations []V1SoftwareRelation `json:"relations"`
}

// V1PairingToken is the public projection returned when a Computer pairing
// action starts. Peer roles are strings so this model remains independent of
// kernel topology enums.
type V1PairingToken struct {
	Token            string    `json:"token"`
	EntityID         string    `json:"entityId"`
	AllowedPeerRoles []string  `json:"allowedPeerRoles"`
	Purpose          string    `json:"purpose,omitempty"`
	ParentNodeID     string    `json:"parentNodeId,omitempty"`
	GuestComputerID  string    `json:"guestComputerId,omitempty"`
	GatewayNodeID    string    `json:"gatewayNodeId,omitempty"`
	CreatedAt        time.Time `json:"createdAt"`
	ExpiresAt        time.Time `json:"expiresAt"`
	UsedAt           time.Time `json:"usedAt,omitempty"`
	PairedNodeID     string    `json:"pairedNodeId,omitempty"`
}

// V1PairingActionResult contains the normalized result of starting or
// claiming a connection pairing action.
type V1PairingActionResult struct {
	Operation  V1Operation     `json:"operation"`
	Pairing    *V1PairingToken `json:"pairing,omitempty"`
	Connection *V1Connection   `json:"connection,omitempty"`
}

type V1Capability struct {
	ID           string    `json:"id"`
	Kind         string    `json:"kind"`
	Name         string    `json:"name"`
	Status       string    `json:"status"`
	Title        string    `json:"title"`
	Summary      string    `json:"summary"`
	NextAction   string    `json:"nextAction,omitempty"`
	ComputerID   string    `json:"computerId,omitempty"`
	Capabilities []string  `json:"capabilities,omitempty"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

type V1CapabilityReason struct {
	Type       string `json:"type"`
	Message    string `json:"message"`
	PackageID  string `json:"packageId,omitempty"`
	ComputerID string `json:"computerId,omitempty"`
	Role       string `json:"role,omitempty"`
	Status     string `json:"status,omitempty"`
	Capability string `json:"capability,omitempty"`
}

type V1ResolutionStep struct {
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	Role    string `json:"role,omitempty"`
	Status  string `json:"status,omitempty"`
	Outcome string `json:"outcome"`
	Message string `json:"message"`
}

type V1CapabilityResolution struct {
	Status            string             `json:"status"`
	SelectedPackageID string             `json:"selectedPackageId,omitempty"`
	SelectedNodeID    string             `json:"selectedNodeId,omitempty"`
	Steps             []V1ResolutionStep `json:"steps"`
}

type V1CapabilityExplanation struct {
	Capability V1Capability           `json:"capability"`
	Reasons    []V1CapabilityReason   `json:"reasons"`
	Resolution V1CapabilityResolution `json:"resolution"`
}

type V1SoftwarePackage struct {
	ID                  string    `json:"id"`
	Name                string    `json:"name"`
	Roles               []string  `json:"roles"`
	SourceKind          string    `json:"sourceKind,omitempty"`
	Version             string    `json:"version,omitempty"`
	InstalledBy         string    `json:"installedBy,omitempty"`
	RuntimeID           string    `json:"runtimeId,omitempty"`
	Capabilities        []string  `json:"capabilities,omitempty"`
	Status              string    `json:"status,omitempty"`
	Ownership           string    `json:"ownership,omitempty"`
	Provides            []string  `json:"provides,omitempty"`
	ObservedByPackageID string    `json:"observedByPackageId"`
	ObservedAt          time.Time `json:"observedAt"`
}

// V1ComputerPackage places runtime observations beneath the Package that owns
// their identity or lifecycle. Workers instantiate this Package; Containers
// appear only beneath the Manager Package that created them.
type V1ComputerPackage struct {
	V1SoftwarePackage
	Workers       []V1SoftwareWorker    `json:"workers"`
	Containers    []V1SoftwareContainer `json:"containers"`
	Installations []V1Installation      `json:"installations"`
}

type V1Installation struct {
	ID                  string    `json:"id"`
	Name                string    `json:"name"`
	Version             string    `json:"version,omitempty"`
	Status              string    `json:"status"`
	PackageID           string    `json:"packageId"`
	Provides            []string  `json:"provides,omitempty"`
	ObservedByPackageID string    `json:"observedByPackageId"`
	ObservedAt          time.Time `json:"observedAt"`
}

type V1SoftwareWorker struct {
	ID                  string    `json:"id"`
	PackageID           string    `json:"packageId"`
	BuilderPackageID    string    `json:"builderPackageId,omitempty"`
	ContainerID         string    `json:"containerId,omitempty"`
	ManagerPackageID    string    `json:"managerPackageId,omitempty"`
	Status              string    `json:"status"`
	Health              string    `json:"health,omitempty"`
	Ownership           string    `json:"ownership,omitempty"`
	ObservedByPackageID string    `json:"observedByPackageId"`
	ObservedAt          time.Time `json:"observedAt"`
}

type V1SoftwareContainer struct {
	ID                  string    `json:"id"`
	ManagerPackageID    string    `json:"managerPackageId"`
	RuntimeID           string    `json:"runtimeId,omitempty"`
	Status              string    `json:"status"`
	Health              string    `json:"health,omitempty"`
	Ownership           string    `json:"ownership,omitempty"`
	ObservedByPackageID string    `json:"observedByPackageId"`
	ObservedAt          time.Time `json:"observedAt"`
	WorkerIDs           []string  `json:"workerIds"`
}

// V1ComputerPackets is the non-software half of the Computer hierarchy.
// Packet identities are exposed only when an observer can report them without
// leaking a path, address, serial number, or provider-native identifier.
type V1ComputerPackets struct {
	Volumes     V1PacketCollection `json:"volumes"`
	Networks    V1PacketCollection `json:"networks"`
	Peripherals V1PacketCollection `json:"peripherals"`
}

type V1PacketCollection struct {
	Status        string     `json:"status"`
	ManagedCount  int        `json:"managedCount,omitempty"`
	ExternalCount int        `json:"externalCount,omitempty"`
	Items         []V1Packet `json:"items"`
	ObservedAt    time.Time  `json:"observedAt,omitempty"`
}

type V1Packet struct {
	ID                  string                     `json:"id"`
	Kind                string                     `json:"kind"`
	Name                string                     `json:"name"`
	Status              string                     `json:"status"`
	Capabilities        []string                   `json:"capabilities,omitempty"`
	Volume              *V1VolumePacketSummary     `json:"volume,omitempty"`
	Network             *V1NetworkPacketSummary    `json:"network,omitempty"`
	Peripheral          *V1PeripheralPacketSummary `json:"peripheral,omitempty"`
	ObservedByPackageID string                     `json:"observedByPackageId"`
	ObservedAt          time.Time                  `json:"observedAt"`
}

type V1VolumePacketSummary struct {
	Scope          string `json:"scope,omitempty"`
	CapacityBytes  uint64 `json:"capacityBytes,omitempty"`
	AvailableBytes uint64 `json:"availableBytes,omitempty"`
	Writable       bool   `json:"writable,omitempty"`
}

type V1NetworkPacketSummary struct {
	Online         bool `json:"online"`
	PrivateNetwork bool `json:"privateNetwork,omitempty"`
	InterfaceCount int  `json:"interfaceCount,omitempty"`
}

type V1PeripheralPacketSummary struct {
	Class string `json:"class"`
	Count int    `json:"count,omitempty"`
}

type V1SoftwareRelation struct {
	From                string    `json:"from"`
	To                  string    `json:"to"`
	Kind                string    `json:"kind"`
	Evidence            []string  `json:"evidence,omitempty"`
	Confidence          string    `json:"confidence,omitempty"`
	ObservedByPackageID string    `json:"observedByPackageId"`
	ObservedAt          time.Time `json:"observedAt"`
}

// V1CompositionView is the safe public projection of the active Package
// composition. It deliberately omits executable paths, artifact URLs,
// permissions, secret references, and other host-local manifest details.
type V1CompositionView struct {
	APIVersion           string                          `json:"apiVersion,omitempty"`
	Kind                 string                          `json:"kind,omitempty"`
	ID                   string                          `json:"id,omitempty"`
	Configured           bool                            `json:"configured"`
	Packages             []V1CompositionPackageReference `json:"packages,omitempty"`
	RequiredCapabilities []string                        `json:"requiredCapabilities,omitempty"`
	ActivePackages       []V1CompositionPackage          `json:"activePackages"`
}

type V1CompositionPackageReference struct {
	ID       string `json:"id"`
	Version  string `json:"version,omitempty"`
	Optional bool   `json:"optional,omitempty"`
}

type V1CompositionPackage struct {
	ID           string   `json:"id"`
	Name         string   `json:"name,omitempty"`
	Version      string   `json:"version"`
	Trust        string   `json:"trust"`
	Roles        []string `json:"roles"`
	Kinds        []string `json:"kinds"`
	Surfaces     []string `json:"surfaces,omitempty"`
	Capabilities []string `json:"capabilities,omitempty"`
	Provides     []string `json:"provides,omitempty"`
}

type V1Activity struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"`
	Title      string    `json:"title"`
	Summary    string    `json:"summary"`
	Subject    string    `json:"subject,omitempty"`
	Action     string    `json:"action,omitempty"`
	Message    string    `json:"message,omitempty"`
	OccurredAt time.Time `json:"occurredAt"`
}

// V1Operation is the public projection of a user-visible request lifecycle.
// Provider diagnostics and host-local state must remain behind the runtime
// boundary; Result contains only the normalized operation result.
type V1Operation struct {
	ID          string         `json:"id"`
	EntityID    string         `json:"entityId"`
	Kind        string         `json:"kind"`
	Subject     string         `json:"subject"`
	Status      string         `json:"status"`
	Message     string         `json:"message,omitempty"`
	Result      map[string]any `json:"result,omitempty"`
	CreatedAt   time.Time      `json:"createdAt"`
	UpdatedAt   time.Time      `json:"updatedAt"`
	CompletedAt *time.Time     `json:"completedAt,omitempty"`
}
