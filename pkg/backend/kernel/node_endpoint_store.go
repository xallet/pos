package kernel

import "time"

// NodeEndpointStore is the durable routing endpoint boundary. Endpoint URL
// validation and status effects remain runtime adapter work; kernel admission
// and delivery policy own Node trust and deterministic endpoint selection. The
// store carries only the normalized endpoint record and status.
type NodeEndpointStore interface {
	ListNodeEndpoints(nodeID string) ([]NodeEndpoint, error)
	GetNodeEndpoint(id string) (NodeEndpoint, error)
	PutNodeEndpoint(NodeEndpoint) error
	UpdateNodeEndpointStatus(id string, statusCode int, lastError string, attemptedAt, updatedAt time.Time) error
}
