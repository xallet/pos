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

const (
	EntityActive EntityStatus = "active"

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
)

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
	NodeID       string             `json:"nodeId"`
	EntityID     string             `json:"entityId"`
	Engines      []EngineInventory  `json:"engines"`
	DisplayProbe HostRuntimeDisplay `json:"displayProbe"`
	ObservedAt   time.Time          `json:"observedAt"`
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
	Display   string `json:"display,omitempty"`
	Socket    string `json:"socket,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

type HostRuntimeDisplayWayland struct {
	Available        bool   `json:"available"`
	Display          string `json:"display,omitempty"`
	RuntimeDirectory string `json:"runtimeDirectory,omitempty"`
	Socket           string `json:"socket,omitempty"`
	Reason           string `json:"reason,omitempty"`
}

func (probe HostRuntimeDisplay) NodeCapabilities() []string {
	return uniqueSortedStrings(append([]string{}, probe.Capabilities...))
}

type WorkloadPlacementStatus string

const (
	WorkloadPlacementPlanned WorkloadPlacementStatus = "planned"
)

type WorkloadPlacement struct {
	WorkloadID   string                  `json:"workloadId"`
	LoadID       string                  `json:"loadId,omitempty"`
	PocketID     string                  `json:"pocketId,omitempty"`
	ServiceID    string                  `json:"serviceId"`
	EntityID     string                  `json:"entityId"`
	TargetNodeID string                  `json:"targetNodeId"`
	EngineID     EngineID                `json:"engineId"`
	Revision     int                     `json:"revision"`
	Status       WorkloadPlacementStatus `json:"status"`
	Reason       string                  `json:"reason"`
	CreatedAt    time.Time               `json:"createdAt"`
	UpdatedAt    time.Time               `json:"updatedAt"`
}

type WorkloadPlacementInput struct {
	PreferredNodeID string   `json:"preferredNodeId,omitempty"`
	ExcludeNodeID   string   `json:"-"`
	ExcludeNodeIDs  []string `json:"-"`
}

type WorkloadReplicaMember struct {
	Ordinal    int               `json:"ordinal"`
	WorkloadID string            `json:"workloadId"`
	LoadID     string            `json:"loadId,omitempty"`
	Placement  WorkloadPlacement `json:"placement"`
}

type WorkloadReplicaSet struct {
	ParentWorkloadID string                  `json:"parentWorkloadId"`
	ServiceID        string                  `json:"serviceId"`
	DesiredReplicas  int                     `json:"desiredReplicas"`
	Members          []WorkloadReplicaMember `json:"members"`
	UpdatedAt        time.Time               `json:"updatedAt"`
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

type WorkloadGrant struct {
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

type WorkloadGrantInput struct {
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

// Pocket grants are the canonical names. Workload grant names remain as
// compatibility aliases for existing clients and persisted control-plane
// records.
type PocketGrant = WorkloadGrant
type PocketGrantInput = WorkloadGrantInput

type WorkloadApprovalStatus string

const (
	WorkloadApprovalPending  WorkloadApprovalStatus = "pending"
	WorkloadApprovalApproved WorkloadApprovalStatus = "approved"
	WorkloadApprovalRejected WorkloadApprovalStatus = "rejected"
)

type WorkloadApproval struct {
	ID                string                 `json:"id"`
	EntityID          string                 `json:"entityId"`
	GrantID           string                 `json:"grantId"`
	WorkloadID        string                 `json:"workloadId"`
	LoadID            string                 `json:"loadId,omitempty"`
	PocketID          string                 `json:"pocketId,omitempty"`
	ServiceID         string                 `json:"serviceId"`
	TargetNodeID      string                 `json:"targetNodeId"`
	PlacementRevision int                    `json:"placementRevision"`
	Action            string                 `json:"action"`
	Status            WorkloadApprovalStatus `json:"status"`
	RequestedByNodeID string                 `json:"requestedByNodeId"`
	ApprovedByNodeID  string                 `json:"approvedByNodeId,omitempty"`
	CreatedAt         time.Time              `json:"createdAt"`
	UpdatedAt         time.Time              `json:"updatedAt"`
}

type PocketApproval = WorkloadApproval

type WorkloadObservation struct {
	WorkloadID        string         `json:"workloadId"`
	LoadID            string         `json:"loadId,omitempty"`
	PocketID          string         `json:"pocketId,omitempty"`
	ServiceID         string         `json:"serviceId"`
	EntityID          string         `json:"entityId"`
	NodeID            string         `json:"nodeId"`
	PlacementRevision int            `json:"placementRevision"`
	DesiredStatus     WorkloadStatus `json:"desiredStatus"`
	Status            WorkloadStatus `json:"status"`
	Message           string         `json:"message,omitempty"`
	Health            HealthState    `json:"health"`
	ObservedAt        time.Time      `json:"observedAt"`
}

type WorkloadLease struct {
	WorkloadID   string    `json:"workloadId"`
	LoadID       string    `json:"loadId,omitempty"`
	PocketID     string    `json:"pocketId,omitempty"`
	EntityID     string    `json:"entityId"`
	HolderNodeID string    `json:"holderNodeId"`
	Token        string    `json:"token"`
	ExpiresAt    time.Time `json:"expiresAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

type RemoteWorkloadCommandInput struct {
	SourceNodeID      string         `json:"sourceNodeId"`
	WorkloadID        string         `json:"workloadId"`
	LoadID            string         `json:"loadId,omitempty"`
	PocketID          string         `json:"pocketId,omitempty"`
	PlacementRevision int            `json:"placementRevision"`
	DesiredStatus     WorkloadStatus `json:"desiredStatus"`
	ApprovalID        string         `json:"approvalId,omitempty"`
	IdempotencyKey    string         `json:"idempotencyKey"`
	Signature         string         `json:"signature"`
}

type RemoteWorkloadCommandRecord struct {
	ID                string         `json:"id"`
	SourceNodeID      string         `json:"sourceNodeId"`
	TargetNodeID      string         `json:"targetNodeId"`
	WorkloadID        string         `json:"workloadId"`
	LoadID            string         `json:"loadId,omitempty"`
	PocketID          string         `json:"pocketId,omitempty"`
	ServiceID         string         `json:"serviceId"`
	EngineID          EngineID       `json:"engineId"`
	PlacementRevision int            `json:"placementRevision"`
	DesiredStatus     WorkloadStatus `json:"desiredStatus"`
	ApprovalID        string         `json:"approvalId,omitempty"`
	IdempotencyKey    string         `json:"idempotencyKey"`
	Status            string         `json:"status"`
	AcceptedAt        time.Time      `json:"acceptedAt"`
}

type RemoteWorkloadLogInput struct {
	SourceNodeID      string `json:"sourceNodeId"`
	WorkloadID        string `json:"workloadId"`
	LoadID            string `json:"loadId,omitempty"`
	PocketID          string `json:"pocketId,omitempty"`
	PlacementRevision int    `json:"placementRevision"`
	ApprovalID        string `json:"approvalId"`
	Tail              int    `json:"tail"`
	Nonce             string `json:"nonce"`
	Signature         string `json:"signature"`
}

type RemoteWorkloadLogResult struct {
	WorkloadID string    `json:"workloadId"`
	LoadID     string    `json:"loadId,omitempty"`
	PocketID   string    `json:"pocketId,omitempty"`
	NodeID     string    `json:"nodeId"`
	Logs       []string  `json:"logs"`
	ObservedAt time.Time `json:"observedAt"`
}
