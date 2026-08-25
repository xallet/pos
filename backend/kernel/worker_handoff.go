package kernel

import (
	"fmt"
	"strings"

	"github.com/akive/xallet/backend/protocol"
)

type WorkerHandoffDecision string

const (
	WorkerHandoffAllowed WorkerHandoffDecision = "allowed"
	WorkerHandoffBlocked WorkerHandoffDecision = "blocked"
)

// WorkerHandoffPolicy describes the host-independent safety choices made by
// the kernel. A runtime must opt into restart or checkpoint behavior instead
// of silently assuming that every Worker can move between Nodes.
type WorkerHandoffPolicy struct {
	AllowRestart    bool `json:"allowRestart"`
	AllowCheckpoint bool `json:"allowCheckpoint"`
}

// WorkerHandoffCandidate is the target Node's neutral capability projection.
// It deliberately contains no engine name, command, path, or provider data.
type WorkerHandoffCandidate struct {
	NodeID             string `json:"nodeId"`
	PackageID          string `json:"packageId"`
	Trusted            bool   `json:"trusted"`
	Ready              bool   `json:"ready"`
	PackageAvailable   bool   `json:"packageAvailable"`
	SupportsCheckpoint bool   `json:"supportsCheckpoint"`
}

// WorkerHandoffPlan is the safe decision that a runtime can carry over its
// signed RPC boundary. It explains a block without exposing private host
// details and never authorizes a target by itself.
type WorkerHandoffPlan struct {
	RequestID        string                     `json:"requestId"`
	WorkerID         string                     `json:"workerId"`
	PackageID        string                     `json:"packageId"`
	SourceNodeID     string                     `json:"sourceNodeId"`
	TargetNodeID     string                     `json:"targetNodeId"`
	Mode             protocol.WorkerHandoffMode `json:"mode"`
	Decision         WorkerHandoffDecision      `json:"decision"`
	RequiresApproval bool                       `json:"requiresApproval,omitempty"`
	Reason           string                     `json:"reason"`
}

// PlanWorkerHandoff applies the neutral admission rules before a runtime
// starts source/target reconciliation. It does not stop or start anything.
func PlanWorkerHandoff(
	request protocol.WorkerHandoffRequest,
	candidate WorkerHandoffCandidate,
	policy WorkerHandoffPolicy,
) (WorkerHandoffPlan, error) {
	if err := request.Validate(); err != nil {
		return WorkerHandoffPlan{}, err
	}
	plan := WorkerHandoffPlan{
		RequestID:    request.RequestID,
		WorkerID:     request.WorkerID,
		PackageID:    request.PackageID,
		SourceNodeID: request.SourceNodeID,
		TargetNodeID: request.TargetNodeID,
		Mode:         request.Mode,
		Decision:     WorkerHandoffBlocked,
	}
	blocked := func(reason string, approval bool) (WorkerHandoffPlan, error) {
		plan.Reason = reason
		plan.RequiresApproval = approval
		return plan, nil
	}

	if candidate.NodeID != request.TargetNodeID {
		return blocked("target Node is not the selected handoff candidate", false)
	}
	if candidate.PackageID != request.PackageID {
		return blocked("target Node does not provide the selected Worker Package", false)
	}
	if !candidate.Trusted {
		return blocked("target Node is not trusted for Worker execution", false)
	}
	if !candidate.Ready {
		return blocked("target Node is not ready for Worker execution", true)
	}
	if !candidate.PackageAvailable {
		return blocked("target Node does not have the Worker Package installed", false)
	}

	switch request.Mode {
	case protocol.WorkerHandoffRestart:
		if request.Stateful {
			return blocked("stateful Workers require checkpoint handoff", false)
		}
		if !policy.AllowRestart {
			return blocked("restart handoff is disabled by policy", false)
		}
	case protocol.WorkerHandoffCheckpoint:
		if !request.Stateful {
			return blocked("checkpoint handoff is reserved for stateful Workers", false)
		}
		if !policy.AllowCheckpoint || !candidate.SupportsCheckpoint {
			return blocked("checkpoint handoff is unavailable for the selected target", false)
		}
	}

	if request.Authorization == nil {
		return blocked("Worker handoff requires an approval context", true)
	}
	if err := request.ValidateAuthorization(); err != nil {
		if authorizationMatchesHandoff(request) && !request.Authorization.AllowsAction() {
			return blocked(authorizationReason(request.Authorization.Decision), true)
		}
		return WorkerHandoffPlan{}, err
	}
	plan.Decision = WorkerHandoffAllowed
	plan.Reason = "target Node is eligible and the handoff is authorized"
	return plan, nil
}

func authorizationMatchesHandoff(request protocol.WorkerHandoffRequest) bool {
	authorization := request.Authorization
	if authorization == nil {
		return false
	}
	return authorization.Action == "handoff" && authorization.Capability == "worker.handoff" &&
		authorization.PackageID == request.PackageID && authorization.WorkerID == request.WorkerID &&
		authorization.NodeID == request.SourceNodeID && authorization.TargetNodeID == request.TargetNodeID &&
		authorization.PocketID == request.PocketID && authorization.ItemID == request.ItemID
}

func authorizationReason(decision protocol.AuthorizationDecision) string {
	switch decision {
	case protocol.AuthorizationPending:
		return "Worker handoff is waiting for approval"
	case protocol.AuthorizationDenied:
		return "Worker handoff was denied"
	default:
		return fmt.Sprintf("Worker handoff authorization decision is %q", strings.TrimSpace(string(decision)))
	}
}
