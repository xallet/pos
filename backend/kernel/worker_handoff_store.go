package kernel

import (
	"time"

	packageprotocol "github.com/akive/xallet/backend/protocol"
)

// WorkerHandoffStore is the durable boundary for the neutral handoff
// operation receipt. Runtime owns record validation, transition admission,
// authorization, and source/target execution effects.
type WorkerHandoffStore interface {
	GetWorkerHandoff(id string) (packageprotocol.WorkerHandoffRecord, error)
	GetWorkerHandoffByIdempotency(key string) (packageprotocol.WorkerHandoffRecord, error)
	ListWorkerHandoffs(limit int) ([]packageprotocol.WorkerHandoffRecord, error)
	PutWorkerHandoff(packageprotocol.WorkerHandoffRecord) error
	UpdateWorkerHandoffStage(id string, stage packageprotocol.WorkerHandoffStage, reason string, retryable bool, updatedAt time.Time) error
	SetWorkerHandoffTargetLoad(id, targetLoadID string, updatedAt time.Time) error
}
