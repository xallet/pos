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
