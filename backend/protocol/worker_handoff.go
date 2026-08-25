package protocol

import (
	"fmt"
	"strings"
	"time"
)

// WorkerHandoffProtocolVersion is the neutral control-plane contract for
// moving a Worker intent between trusted Nodes. It transfers identity and
// declarative intent, never a process, host path, credential, or provider
// payload.
const WorkerHandoffProtocolVersion = "xallet.worker.handoff.v1"

type WorkerHandoffMode string

const (
	// WorkerHandoffRestart recreates a stateless Worker from its declarative
	// Pocket/Package configuration at the target Node.
	WorkerHandoffRestart WorkerHandoffMode = "restart"
	// WorkerHandoffCheckpoint is reserved for Workers whose Package and target
	// explicitly support a portable state checkpoint.
	WorkerHandoffCheckpoint WorkerHandoffMode = "checkpoint"
)

type WorkerHandoffStage string

const (
	WorkerHandoffRequested     WorkerHandoffStage = "requested"
	WorkerHandoffPrepared      WorkerHandoffStage = "prepared"
	WorkerHandoffSourceStopped WorkerHandoffStage = "source-stopped"
	WorkerHandoffTargetStarted WorkerHandoffStage = "target-started"
	WorkerHandoffCommitted     WorkerHandoffStage = "committed"
	WorkerHandoffCancelled     WorkerHandoffStage = "cancelled"
	WorkerHandoffFailed        WorkerHandoffStage = "failed"
)

// WorkerHandoffRequest is the identity and intent exchanged over IPC/RPC.
// Provider-specific configuration remains in the Pocket/Package contract and
// is re-resolved by the target Node.
type WorkerHandoffRequest struct {
	Protocol          string                `json:"protocol"`
	RequestID         string                `json:"requestId"`
	IdempotencyKey    string                `json:"idempotencyKey"`
	SourceLoadID      string                `json:"sourceLoadId,omitempty"`
	WorkerID          string                `json:"workerId"`
	PackageID         string                `json:"packageId"`
	SourceNodeID      string                `json:"sourceNodeId"`
	TargetNodeID      string                `json:"targetNodeId"`
	ContainerID       string                `json:"containerId,omitempty"`
	PocketID          string                `json:"pocketId,omitempty"`
	ItemID            string                `json:"itemId,omitempty"`
	Mode              WorkerHandoffMode     `json:"mode"`
	DesiredStatus     string                `json:"desiredStatus"`
	Stateful          bool                  `json:"stateful,omitempty"`
	CapabilityContext []string              `json:"capabilityContext,omitempty"`
	Authorization     *AuthorizationContext `json:"authorization,omitempty"`
	Deadline          time.Time             `json:"deadline,omitempty"`
}

func (request WorkerHandoffRequest) Validate() error {
	if request.Protocol != WorkerHandoffProtocolVersion {
		return fmt.Errorf("unsupported Worker handoff protocol %q", request.Protocol)
	}
	for name, value := range map[string]string{
		"request id": request.RequestID, "idempotency key": request.IdempotencyKey,
		"Worker id": request.WorkerID, "Package id": request.PackageID,
		"source Node id": request.SourceNodeID, "target Node id": request.TargetNodeID,
	} {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("Worker handoff %s is required", name)
		}
	}
	if request.SourceNodeID == request.TargetNodeID {
		return fmt.Errorf("Worker handoff source and target Nodes must differ")
	}
	if request.Mode != WorkerHandoffRestart && request.Mode != WorkerHandoffCheckpoint {
		return fmt.Errorf("unsupported Worker handoff mode %q", request.Mode)
	}
	if request.Mode == WorkerHandoffCheckpoint && !request.Stateful {
		return fmt.Errorf("checkpoint Worker handoff must be stateful")
	}
	if strings.ToLower(strings.TrimSpace(request.DesiredStatus)) != "running" {
		return fmt.Errorf("Worker handoff desired status must be running")
	}
	if request.Authorization != nil {
		if err := request.Authorization.Validate(); err != nil {
			return fmt.Errorf("Worker handoff authorization: %w", err)
		}
	}
	return nil
}

// ValidateAuthorization checks the kernel-issued context against this exact
// handoff. It is intentionally separate from Validate so a planner can reject
// a well-formed request as pending approval without treating it as malformed.
func (request WorkerHandoffRequest) ValidateAuthorization() error {
	if request.Authorization == nil {
		return fmt.Errorf("Worker handoff authorization is required")
	}
	authorization := request.Authorization
	if authorization.Action != "handoff" || authorization.Capability != "worker.handoff" {
		return fmt.Errorf("Worker handoff authorization does not describe handoff")
	}
	if authorization.PackageID != request.PackageID || authorization.WorkerID != request.WorkerID ||
		authorization.NodeID != request.SourceNodeID || authorization.TargetNodeID != request.TargetNodeID ||
		authorization.PocketID != request.PocketID || authorization.ItemID != request.ItemID {
		return fmt.Errorf("Worker handoff authorization does not match the request")
	}
	if !authorization.AllowsAction() {
		return fmt.Errorf("Worker handoff authorization is not approved")
	}
	return nil
}

// WorkerHandoffRecord is the durable, provider-neutral operation projection.
type WorkerHandoffRecord struct {
	PocketID       string             `json:"pocketId,omitempty"`
	ItemID         string             `json:"itemId,omitempty"`
	ApprovalID     string             `json:"approvalId,omitempty"`
	ID             string             `json:"id"`
	Protocol       string             `json:"protocol"`
	RequestID      string             `json:"requestId"`
	IdempotencyKey string             `json:"idempotencyKey"`
	WorkerID       string             `json:"workerId"`
	PackageID      string             `json:"packageId"`
	SourceNodeID   string             `json:"sourceNodeId"`
	TargetNodeID   string             `json:"targetNodeId"`
	Mode           WorkerHandoffMode  `json:"mode"`
	Stage          WorkerHandoffStage `json:"stage"`
	TargetLoadID   string             `json:"targetLoadId,omitempty"`
	Reason         string             `json:"reason,omitempty"`
	Retryable      bool               `json:"retryable,omitempty"`
	Checkpoint     *WorkerCheckpoint  `json:"checkpoint,omitempty"`
	CreatedAt      time.Time          `json:"createdAt"`
	UpdatedAt      time.Time          `json:"updatedAt"`
}

func (record WorkerHandoffRecord) Validate() error {
	if strings.TrimSpace(record.ID) == "" {
		return fmt.Errorf("Worker handoff record id is required")
	}
	if record.Protocol != WorkerHandoffProtocolVersion {
		return fmt.Errorf("unsupported Worker handoff record protocol %q", record.Protocol)
	}
	request := WorkerHandoffRequest{
		Protocol:       record.Protocol,
		RequestID:      record.RequestID,
		IdempotencyKey: record.IdempotencyKey,
		WorkerID:       record.WorkerID,
		PackageID:      record.PackageID,
		SourceNodeID:   record.SourceNodeID,
		TargetNodeID:   record.TargetNodeID,
		Mode:           record.Mode,
		DesiredStatus:  "running",
		Stateful:       record.Mode == WorkerHandoffCheckpoint,
	}
	if err := request.Validate(); err != nil {
		return err
	}
	if !workerHandoffStageValid(record.Stage) {
		return fmt.Errorf("unsupported Worker handoff stage %q", record.Stage)
	}
	if record.Checkpoint != nil {
		if err := record.Checkpoint.Validate(); err != nil {
			return fmt.Errorf("Worker handoff checkpoint: %w", err)
		}
		if record.Checkpoint.WorkerID != record.WorkerID || record.Checkpoint.PackageID != record.PackageID {
			return fmt.Errorf("Worker handoff checkpoint identity does not match record")
		}
	}
	if record.Mode == WorkerHandoffCheckpoint && record.Checkpoint == nil {
		return fmt.Errorf("checkpoint Worker handoff record requires a checkpoint")
	}
	return nil
}

// ValidateWorkerHandoffTransition keeps source and target reconciliation
// monotonic. A failed or cancelled handoff is terminal; a new request must
// use a new request/idempotency key.
func ValidateWorkerHandoffTransition(from, to WorkerHandoffStage) error {
	if from == to {
		return nil
	}
	if from == WorkerHandoffRequested && (to == WorkerHandoffPrepared || to == WorkerHandoffCancelled || to == WorkerHandoffFailed) {
		return nil
	}
	if from == WorkerHandoffPrepared && (to == WorkerHandoffSourceStopped || to == WorkerHandoffCancelled || to == WorkerHandoffFailed) {
		return nil
	}
	if from == WorkerHandoffSourceStopped && (to == WorkerHandoffTargetStarted || to == WorkerHandoffFailed) {
		return nil
	}
	if from == WorkerHandoffTargetStarted && (to == WorkerHandoffCommitted || to == WorkerHandoffFailed) {
		return nil
	}
	return fmt.Errorf("invalid Worker handoff transition %q -> %q", from, to)
}

func workerHandoffStageValid(stage WorkerHandoffStage) bool {
	switch stage {
	case WorkerHandoffRequested, WorkerHandoffPrepared, WorkerHandoffSourceStopped,
		WorkerHandoffTargetStarted, WorkerHandoffCommitted, WorkerHandoffCancelled,
		WorkerHandoffFailed:
		return true
	default:
		return false
	}
}
