package kernel

import "time"

// PeerGatewayReceipt is the minimal durable replay-protection record for a
// signed peer request. The request body, path, headers, and signature remain
// outside the kernel record.
type PeerGatewayReceipt struct {
	SignatureHash string    `json:"signatureHash"`
	SourceNodeID  string    `json:"sourceNodeId"`
	RouteLeaseID  string    `json:"routeLeaseId"`
	ExpiresAt     time.Time `json:"expiresAt"`
	AcceptedAt    time.Time `json:"acceptedAt"`
}

// PeerGatewayReceiptStore is the durable one-time-use boundary for signed
// peer gateway requests.
type PeerGatewayReceiptStore interface {
	PrunePeerGatewayReceipts(expiredAt time.Time) error
	RecordPeerGatewayReceipt(PeerGatewayReceipt) (bool, error)
}
