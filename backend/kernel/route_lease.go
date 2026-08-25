package kernel

import "time"

type RouteLeaseStatus string

const (
	RouteLeaseActive   RouteLeaseStatus = "active"
	RouteLeaseReleased RouteLeaseStatus = "released"
	RouteLeaseExpired  RouteLeaseStatus = "expired"
)

// RouteLease is the neutral, replicated reservation for an entity-visible
// Pocket route. Provider listeners, peer trust, expiry policy, and gateway
// admission remain runtime concerns.
type RouteLease struct {
	ID           string           `json:"id"`
	EntityID     string           `json:"entityId"`
	PocketID     string           `json:"pocketId"`
	RouteKey     string           `json:"routeKey"`
	SourceNodeID string           `json:"sourceNodeId"`
	TargetNodeID string           `json:"targetNodeId"`
	Network      string           `json:"network,omitempty"`
	FromService  string           `json:"fromService"`
	ToService    string           `json:"toService"`
	Endpoint     string           `json:"endpoint"`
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

// RouteLeaseStore is the durable boundary for replicated route reservations.
// Runtime owns route derivation and determines which records are admissible.
type RouteLeaseStore interface {
	GetRouteLease(id string) (RouteLease, error)
	ListRouteLeases(pocketID string) ([]RouteLease, error)
	PutRouteLease(RouteLease) error
}
