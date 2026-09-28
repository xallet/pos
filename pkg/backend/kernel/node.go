package kernel

import "time"

// NodeKind describes the place in an Entity's computer topology. A Host Node
// is an Entity's primary computer; a Guest Node is connected to that Entity
// through a Host or another Guest. Link peers are attached to a Node and do
// not create another Node by themselves.
type NodeKind string

const (
	NodeKindHost  NodeKind = "host"
	NodeKindGuest NodeKind = "guest"
)

// PeerRole describes the function of one runtime participant beneath a Node.
type PeerRole string

const (
	PeerRoleMain PeerRole = "main"
	PeerRoleSync PeerRole = "sync"
	PeerRoleLink PeerRole = "link"
)

type NodePlacement string

const (
	NodePlacementDevice NodePlacement = "device"
	NodePlacementRemote NodePlacement = "remote"
)

type NodeTrustLevel string

const (
	NodeTrustUntrusted NodeTrustLevel = "untrusted"
	NodeTrustPaired    NodeTrustLevel = "paired"
	NodeTrustTrusted   NodeTrustLevel = "trusted"
)

// NodeRecord is the durable neutral identity and trust record for one
// runtime participant. Provider and host observations are stored separately.
type NodeRecord struct {
	NodeID       string        `json:"nodeId"`
	EntityID     string        `json:"entityId"`
	NodeKind     NodeKind      `json:"nodeKind,omitempty"`
	PeerRole     PeerRole      `json:"peerRole,omitempty"`
	ParentNodeID string        `json:"parentNodeId,omitempty"`
	Placement    NodePlacement `json:"placement"`
	Platform     string        `json:"platform"`
	Capabilities []string      `json:"capabilities"`
	PublicKey    string        `json:"publicKey,omitempty"`
	// RPCCertificate is the paired public mTLS certificate for this runtime
	// Node. Link peers do not require one because they do not host Node RPC.
	RPCCertificate string         `json:"rpcCertificate,omitempty"`
	TrustLevel     NodeTrustLevel `json:"trustLevel"`
	LastSeen       time.Time      `json:"lastSeen"`
	SyncCursor     string         `json:"syncCursor,omitempty"`
	RegisteredAt   time.Time      `json:"registeredAt"`
	UpdatedAt      time.Time      `json:"updatedAt"`
}

type NodeRecordInput struct {
	NodeID         string         `json:"nodeId,omitempty"`
	EntityID       string         `json:"entityId"`
	NodeKind       NodeKind       `json:"nodeKind,omitempty"`
	PeerRole       PeerRole       `json:"peerRole,omitempty"`
	ParentNodeID   string         `json:"parentNodeId,omitempty"`
	Placement      NodePlacement  `json:"placement"`
	Platform       string         `json:"platform"`
	Capabilities   []string       `json:"capabilities,omitempty"`
	PublicKey      string         `json:"publicKey,omitempty"`
	RPCCertificate string         `json:"rpcCertificate,omitempty"`
	TrustLevel     NodeTrustLevel `json:"trustLevel,omitempty"`
	LastSeen       time.Time      `json:"lastSeen,omitempty"`
	SyncCursor     string         `json:"syncCursor,omitempty"`
}

// NodePeer is one running participant attached to a Node. A Main peer owns
// the local xalletd runtime, a Sync peer represents xalletd on a Guest Node,
// and Link peers are user-facing client integrations.
type NodePeer struct {
	PeerID       string         `json:"peerId"`
	PeerRole     PeerRole       `json:"peerRole"`
	Platform     string         `json:"platform,omitempty"`
	Capabilities []string       `json:"capabilities,omitempty"`
	PublicKey    string         `json:"publicKey,omitempty"`
	TrustLevel   NodeTrustLevel `json:"trustLevel"`
	LastSeen     time.Time      `json:"lastSeen"`
	SyncCursor   string         `json:"syncCursor,omitempty"`
	RegisteredAt time.Time      `json:"registeredAt"`
	UpdatedAt    time.Time      `json:"updatedAt"`
}

// NodeTopology is the product-facing aggregate for one computer or remote
// placement. A Node has one Main or Sync peer and may have many Link peers.
type NodeTopology struct {
	NodeID       string         `json:"nodeId"`
	EntityID     string         `json:"entityId"`
	NodeKind     NodeKind       `json:"nodeKind,omitempty"`
	Placement    NodePlacement  `json:"placement"`
	Platform     string         `json:"platform"`
	TrustLevel   NodeTrustLevel `json:"trustLevel"`
	LastSeen     time.Time      `json:"lastSeen"`
	RegisteredAt time.Time      `json:"registeredAt"`
	UpdatedAt    time.Time      `json:"updatedAt"`
	Peers        []NodePeer     `json:"peers"`
}
