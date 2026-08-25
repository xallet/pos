package kernel

import "time"

// NodeEndpointStore is the durable routing endpoint boundary. Endpoint URL
// validation, trust admission, and delivery selection remain runtime policy;
// the kernel contract carries only the normalized endpoint record and status.
type NodeEndpointStore interface {
	ListNodeEndpoints(nodeID string) ([]NodeEndpoint, error)
	GetNodeEndpoint(id string) (NodeEndpoint, error)
	PutNodeEndpoint(NodeEndpoint) error
	UpdateNodeEndpointStatus(id string, statusCode int, lastError string, attemptedAt, updatedAt time.Time) error
}
