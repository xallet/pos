package kernel

import (
	"encoding/json"
	"time"
)

// ChannelEvent is the normalized event contract produced by an account or
// provider adapter. Adapter identity is retained as metadata; provider
// payloads remain opaque maps and are filtered before delivery.
type ChannelEvent struct {
	ID                string         `json:"id"`
	ContentID         string         `json:"contentId,omitempty"`
	PayloadCID        string         `json:"payloadCid,omitempty"`
	AdapterID         string         `json:"adapterId"`
	Provider          string         `json:"provider"`
	ProviderAccountID string         `json:"providerAccountId,omitempty"`
	ProviderEventID   string         `json:"providerEventId,omitempty"`
	UpstreamKey       string         `json:"upstreamKey,omitempty"`
	Identity          map[string]any `json:"identity,omitempty"`
	SourceNodeID      string         `json:"sourceNodeId,omitempty"`
	AccountBindingID  string         `json:"accountBindingId,omitempty"`
	ChannelID         string         `json:"channelId,omitempty"`
	ChannelName       string         `json:"channelName,omitempty"`
	SenderID          string         `json:"senderId,omitempty"`
	SenderName        string         `json:"senderName,omitempty"`
	EventType         string         `json:"eventType"`
	Text              string         `json:"text,omitempty"`
	Payload           map[string]any `json:"payload,omitempty"`
	OccurredAt        time.Time      `json:"occurredAt,omitempty"`
	ReceivedAt        time.Time      `json:"receivedAt"`
}

type ChannelEventInput struct {
	ID                string         `json:"id,omitempty"`
	AdapterID         string         `json:"adapterId,omitempty"`
	Provider          string         `json:"provider"`
	ProviderAccountID string         `json:"providerAccountId,omitempty"`
	ProviderEventID   string         `json:"providerEventId,omitempty"`
	UpstreamKey       string         `json:"upstreamKey,omitempty"`
	Identity          map[string]any `json:"identity,omitempty"`
	SourceNodeID      string         `json:"sourceNodeId,omitempty"`
	AccountBindingID  string         `json:"accountBindingId,omitempty"`
	ChannelID         string         `json:"channelId,omitempty"`
	ChannelName       string         `json:"channelName,omitempty"`
	SenderID          string         `json:"senderId,omitempty"`
	SenderName        string         `json:"senderName,omitempty"`
	EventType         string         `json:"eventType,omitempty"`
	Text              string         `json:"text,omitempty"`
	Payload           map[string]any `json:"payload,omitempty"`
	OccurredAt        time.Time      `json:"occurredAt,omitempty"`
	ReceivedAt        time.Time      `json:"receivedAt,omitempty"`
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
