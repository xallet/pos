package kernel

import "time"

// EntityIngressRecord is the neutral durable declaration for one Entity
// ingress route. Runtime owns hostname/path/TLS validation and target
// selection.
type EntityIngressRecord struct {
	ID               string    `json:"id"`
	EntityID         string    `json:"entityId"`
	Name             string    `json:"name"`
	Hostname         string    `json:"hostname,omitempty"`
	PathPrefix       string    `json:"pathPrefix"`
	TargetCapability string    `json:"targetCapability"`
	TLS              string    `json:"tls"`
	Enabled          bool      `json:"enabled"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

// EntityIngressStore is the durable boundary for Entity ingress declarations.
type EntityIngressStore interface {
	GetEntityIngress(id string) (EntityIngressRecord, error)
	ListEntityIngresses() ([]EntityIngressRecord, error)
	PutEntityIngress(EntityIngressRecord) error
}
