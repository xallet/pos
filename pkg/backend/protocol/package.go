// Package protocol contains the neutral wire contracts shared by the Xallet
// kernel and separately built Package projects. It must not import runtime
// providers, persistence, or interface implementations.
package protocol

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const PackageProtocolVersion = "xallet.package.v1"

const (
	OperationStateGet    = "state.get"
	OperationStatePut    = "state.put"
	OperationStateDelete = "state.delete"
)

type Role string

const (
	RoleOrganizer Role = "organizer"
	RoleManager   Role = "manager"
	RoleBuilder   Role = "builder"
	RoleWorker    Role = "worker"
)

type Requirement struct {
	PackageID  string `json:"packageId,omitempty"`
	Version    string `json:"version,omitempty"`
	Capability string `json:"capability,omitempty"`
	Role       Role   `json:"role,omitempty"`
}

// Request is the only kernel-to-Package invocation shape. Payload is
// provider-neutral JSON; credentials and database handles never cross it.
type Request struct {
	Protocol          string          `json:"protocol"`
	RequestID         string          `json:"requestId"`
	PackageID         string          `json:"packageId"`
	NodeID            string          `json:"nodeId,omitempty"`
	WorkerID          string          `json:"workerId,omitempty"`
	Operation         string          `json:"operation"`
	CapabilityContext []string        `json:"capabilityContext,omitempty"`
	Deadline          time.Time       `json:"deadline,omitempty"`
	Payload           json.RawMessage `json:"payload,omitempty"`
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
	if request.Protocol != PackageProtocolVersion {
		return fmt.Errorf("unsupported Package protocol %q", request.Protocol)
	}
	if strings.TrimSpace(request.RequestID) == "" {
		return fmt.Errorf("Package request id is required")
	}
	if strings.TrimSpace(request.PackageID) == "" {
		return fmt.Errorf("Package id is required")
	}
	if strings.TrimSpace(request.Operation) == "" {
		return fmt.Errorf("Package operation is required")
	}
	return nil
}

func NewResponse(request Request, payload json.RawMessage) Response {
	return Response{Protocol: PackageProtocolVersion, RequestID: request.RequestID, OK: true, Payload: append(json.RawMessage(nil), payload...)}
}

func NewErrorResponse(request Request, code, message string, retry bool) Response {
	return Response{
		Protocol:  PackageProtocolVersion,
		RequestID: request.RequestID,
		Error:     &Error{Code: code, Message: message, Retry: retry},
	}
}

// ValidateResponse verifies the response envelope shared by every Package
// transport. A transport may add authentication or framing checks, but it
// must not give callers a different protocol contract.
func ValidateResponse(request Request, response Response) error {
	if response.Protocol != PackageProtocolVersion {
		return fmt.Errorf("unsupported Package response protocol %q", response.Protocol)
	}
	if response.RequestID != request.RequestID {
		return fmt.Errorf("Package response request id %q does not match %q", response.RequestID, request.RequestID)
	}
	if response.OK && response.Error != nil {
		return fmt.Errorf("successful Package response contains an error")
	}
	if !response.OK && response.Error == nil {
		return fmt.Errorf("failed Package response is missing an error")
	}
	return nil
}
