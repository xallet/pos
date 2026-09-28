// Package nodecontrol defines the versioned trusted-Node command envelope.
// It is separate from the Package contract because xalletd's Node authority
// is not an observed or installed Computer Package.
package nodecontrol

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const ProtocolVersion = "xallet.node-control.v1"

const (
	OperationLoadCommand                 = "load.command"
	OperationLoadLogs                    = "load.logs"
	OperationLoadExec                    = "load.exec"
	OperationReplicationPull             = "replication.pull"
	OperationReplicationPush             = "replication.push"
	OperationGuestEnrollmentClaim        = "guest-enrollment.claim"
	OperationGuestEnrollmentInventory    = "guest-enrollment.inventory"
	OperationVolumeSnapshotHandoffAttest = "volume-snapshot-handoff.attest"
	OperationWorkerHandoffPrepare        = "worker-handoff.prepare"
	OperationWorkerHandoffActivate       = "worker-handoff.activate"
	OperationWorkerHandoffCancel         = "worker-handoff.cancel"
)

// Request is the only trusted-Node command envelope. Authentication comes
// from certificate-pinned mutual TLS; operation payloads retain their own
// authorization proofs where the kernel requires durable approval evidence.
type Request struct {
	Protocol     string          `json:"protocol"`
	RequestID    string          `json:"requestId"`
	SourceNodeID string          `json:"sourceNodeId"`
	TargetNodeID string          `json:"targetNodeId"`
	Operation    string          `json:"operation"`
	Deadline     time.Time       `json:"deadline,omitempty"`
	Payload      json.RawMessage `json:"payload,omitempty"`
}

type Response struct {
	Protocol  string          `json:"protocol"`
	RequestID string          `json:"requestId"`
	OK        bool            `json:"ok"`
	Error     *Error          `json:"error,omitempty"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}

type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Retry   bool   `json:"retry,omitempty"`
}

func ValidateRequest(request Request) error {
	if request.Protocol != ProtocolVersion {
		return fmt.Errorf("unsupported Node-control protocol %q", request.Protocol)
	}
	if strings.TrimSpace(request.RequestID) == "" {
		return fmt.Errorf("Node-control request id is required")
	}
	if strings.TrimSpace(request.SourceNodeID) == "" {
		return fmt.Errorf("Node-control source Node ID is required")
	}
	if strings.TrimSpace(request.TargetNodeID) == "" {
		return fmt.Errorf("Node-control target Node ID is required")
	}
	if strings.TrimSpace(request.Operation) == "" {
		return fmt.Errorf("Node-control operation is required")
	}
	if len(request.Payload) > 0 && !json.Valid(request.Payload) {
		return fmt.Errorf("Node-control payload must be JSON")
	}
	return nil
}

func NewResponse(request Request, payload json.RawMessage) Response {
	return Response{
		Protocol: ProtocolVersion, RequestID: request.RequestID, OK: true,
		Payload: append(json.RawMessage(nil), payload...),
	}
}

func NewErrorResponse(request Request, code, message string, retry bool) Response {
	return Response{
		Protocol: ProtocolVersion, RequestID: request.RequestID,
		Error: &Error{Code: code, Message: message, Retry: retry},
	}
}

func ValidateResponse(request Request, response Response) error {
	if response.Protocol != ProtocolVersion {
		return fmt.Errorf("unsupported Node-control response protocol %q", response.Protocol)
	}
	if response.RequestID != request.RequestID {
		return fmt.Errorf("Node-control response request id %q does not match %q", response.RequestID, request.RequestID)
	}
	if response.OK && response.Error != nil {
		return fmt.Errorf("successful Node-control response contains an error")
	}
	if !response.OK && response.Error == nil {
		return fmt.Errorf("failed Node-control response is missing an error")
	}
	if len(response.Payload) > 0 && !json.Valid(response.Payload) {
		return fmt.Errorf("Node-control response payload must be JSON")
	}
	return nil
}
