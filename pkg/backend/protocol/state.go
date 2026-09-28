package protocol

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const StateProtocolVersion = "xallet.state.v1"

const (
	StateGet    = "get"
	StatePut    = "put"
	StateDelete = "delete"
)

const MaxStateValueBytes = 1024 * 1024

// StateRequest is the versioned request a Package sends to the kernel-owned
// state broker. PackageID is part of the namespace and is also checked by the
// host-side broker binding; a Package cannot select another Package's state.
type StateRequest struct {
	Protocol        string          `json:"protocol"`
	RequestID       string          `json:"requestId"`
	Operation       string          `json:"operation"`
	PackageID       string          `json:"packageId"`
	Namespace       string          `json:"namespace"`
	Key             string          `json:"key"`
	Value           json.RawMessage `json:"value,omitempty"`
	ExpectedVersion *uint64         `json:"expectedVersion,omitempty"`
}

type StateValue struct {
	PackageID string          `json:"packageId"`
	Namespace string          `json:"namespace"`
	Key       string          `json:"key"`
	Version   uint64          `json:"version"`
	Value     json.RawMessage `json:"value"`
	UpdatedAt time.Time       `json:"updatedAt"`
}

type StateResponse struct {
	Protocol  string      `json:"protocol"`
	RequestID string      `json:"requestId"`
	OK        bool        `json:"ok"`
	Error     *Error      `json:"error,omitempty"`
	Value     *StateValue `json:"value,omitempty"`
}

func ValidateStateRequest(request StateRequest) error {
	if request.Protocol != StateProtocolVersion {
		return fmt.Errorf("unsupported state protocol %q", request.Protocol)
	}
	if strings.TrimSpace(request.RequestID) == "" {
		return fmt.Errorf("state request id is required")
	}
	if err := validateStateIdentity("Package", request.PackageID); err != nil {
		return err
	}
	if err := validateStateIdentity("state namespace", request.Namespace); err != nil {
		return err
	}
	if err := validateStateKey(request.Key); err != nil {
		return err
	}
	switch request.Operation {
	case StateGet, StatePut, StateDelete:
	default:
		return fmt.Errorf("unsupported state operation %q", request.Operation)
	}
	if request.Operation == StatePut {
		if len(request.Value) == 0 {
			return fmt.Errorf("state put requires a JSON value")
		}
		if !json.Valid(request.Value) {
			return fmt.Errorf("state put value must be valid JSON")
		}
		if len(request.Value) > MaxStateValueBytes {
			return fmt.Errorf("state put value exceeds %d bytes", MaxStateValueBytes)
		}
	} else if len(request.Value) > 0 {
		return fmt.Errorf("state %s does not accept a value", request.Operation)
	}
	return nil
}

func NewStateResponse(request StateRequest, value *StateValue) StateResponse {
	return StateResponse{Protocol: StateProtocolVersion, RequestID: request.RequestID, OK: true, Value: cloneStateValue(value)}
}

func NewStateErrorResponse(request StateRequest, code, message string, retry bool) StateResponse {
	return StateResponse{
		Protocol:  StateProtocolVersion,
		RequestID: request.RequestID,
		Error:     &Error{Code: code, Message: message, Retry: retry},
	}
}

func NewStatePackageRequest(state StateRequest) (Request, error) {
	if err := ValidateStateRequest(state); err != nil {
		return Request{}, err
	}
	payload, err := json.Marshal(state)
	if err != nil {
		return Request{}, fmt.Errorf("encode state request: %w", err)
	}
	return Request{
		Protocol:  PackageProtocolVersion,
		RequestID: state.RequestID,
		PackageID: state.PackageID,
		Operation: statePackageOperation(state.Operation),
		Payload:   payload,
	}, nil
}

func StateRequestFromPackage(request Request) (StateRequest, error) {
	operation, ok := stateOperationFromPackage(request.Operation)
	if !ok {
		return StateRequest{}, fmt.Errorf("Package request is not a state operation")
	}
	if err := ValidateRequest(request); err != nil {
		return StateRequest{}, err
	}
	var state StateRequest
	if err := json.Unmarshal(request.Payload, &state); err != nil {
		return StateRequest{}, fmt.Errorf("decode state request: %w", err)
	}
	if state.PackageID != request.PackageID || state.RequestID != request.RequestID || state.Operation != operation {
		return StateRequest{}, fmt.Errorf("state request identity does not match Package request")
	}
	if err := ValidateStateRequest(state); err != nil {
		return StateRequest{}, err
	}
	return state, nil
}

func NewStatePackageResponse(request Request, state StateResponse) (Response, error) {
	if state.Protocol != StateProtocolVersion {
		return Response{}, fmt.Errorf("unsupported state response protocol %q", state.Protocol)
	}
	payload, err := json.Marshal(state)
	if err != nil {
		return Response{}, fmt.Errorf("encode state response: %w", err)
	}
	return Response{
		Protocol:  PackageProtocolVersion,
		RequestID: request.RequestID,
		OK:        state.OK,
		Error:     state.Error,
		Payload:   payload,
	}, nil
}

func StateResponseFromPackage(request Request, response Response) (StateResponse, error) {
	if response.Protocol != PackageProtocolVersion {
		return StateResponse{}, fmt.Errorf("unsupported Package response protocol %q", response.Protocol)
	}
	if response.RequestID != request.RequestID {
		return StateResponse{}, fmt.Errorf("state response request id %q does not match %q", response.RequestID, request.RequestID)
	}
	var state StateResponse
	if err := json.Unmarshal(response.Payload, &state); err != nil {
		return StateResponse{}, fmt.Errorf("decode state response: %w", err)
	}
	if state.Protocol != StateProtocolVersion || state.RequestID != request.RequestID || state.OK != response.OK {
		return StateResponse{}, fmt.Errorf("state response identity does not match Package response")
	}
	return state, nil
}

func statePackageOperation(operation string) string {
	switch operation {
	case StateGet:
		return OperationStateGet
	case StatePut:
		return OperationStatePut
	case StateDelete:
		return OperationStateDelete
	default:
		return ""
	}
}

func stateOperationFromPackage(operation string) (string, bool) {
	switch operation {
	case OperationStateGet:
		return StateGet, true
	case OperationStatePut:
		return StatePut, true
	case OperationStateDelete:
		return StateDelete, true
	default:
		return "", false
	}
}

func validateStateIdentity(label, value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return fmt.Errorf("%s is required", label)
	}
	if strings.ContainsAny(value, "\x00\r\n\\") || hasUnsafePathSegment(value) {
		return fmt.Errorf("%s contains an unsafe value", label)
	}
	return nil
}

func validateStateKey(value string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("state key is required")
	}
	if strings.ContainsAny(value, "\x00\r\n\\") || hasUnsafePathSegment(value) || strings.Contains(value, "//") {
		return fmt.Errorf("state key contains an unsafe value")
	}
	return nil
}

func hasUnsafePathSegment(value string) bool {
	for _, segment := range strings.Split(value, "/") {
		if segment == "." || segment == ".." {
			return true
		}
	}
	return false
}

func cloneStateValue(value *StateValue) *StateValue {
	if value == nil {
		return nil
	}
	cloned := *value
	cloned.Value = append(json.RawMessage(nil), value.Value...)
	return &cloned
}
