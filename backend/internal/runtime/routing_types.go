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
