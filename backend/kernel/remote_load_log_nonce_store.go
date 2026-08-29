package kernel

import "time"

// RemoteLoadLogNonce is the neutral replay-protection record for one signed
// remote Worker-log request.
type RemoteLoadLogNonce struct {
	Nonce        string    `json:"nonce"`
	SourceNodeID string    `json:"sourceNodeId"`
	LoadID       string    `json:"loadId"`
	CreatedAt    time.Time `json:"createdAt"`
}

// RemoteLoadLogNonceStore is the durable one-time-use boundary for remote log
// requests. Runtime owns source trust, placement, and approval checks.
type RemoteLoadLogNonceStore interface {
	PruneRemoteLoadLogNonces(olderThan time.Time) error
	RecordRemoteLoadLogNonce(RemoteLoadLogNonce) (bool, error)
}

// RemoteLoadNonce and RemoteLoadNonceStore are the generic replay boundary
// shared by signed remote Load operations. The original storage contract was
// named for remote logs; retaining the aliases lets the existing SQLite table
// protect other non-idempotent remote actions without adding another schema
// migration or pretending that command output is durable state.
type RemoteLoadNonce = RemoteLoadLogNonce
type RemoteLoadNonceStore = RemoteLoadLogNonceStore
