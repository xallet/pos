// Package secretdelivery defines the private, one-time secret delivery
// contract used by long-running Xallet Packages. It is deliberately separate
// from xallet.plugin.v1: secret values must never appear in ordinary Package
// request or response payloads.
package secretdelivery

import (
	"fmt"
	"regexp"
	"strings"
)

const Version = "xallet.secret-delivery.v1"

const (
	// EndpointEnvironment and SessionEnvironment are startup-scoped Package
	// configuration. The session authenticates one Package process to the
	// host-only delivery endpoint; it is not secret material delivered to a
	// workload.
	EndpointEnvironment = "XALLET_SECRET_DELIVERY_ENDPOINT"
	SessionEnvironment  = "XALLET_SECRET_DELIVERY_SESSION"

	// ReferenceName and Capability make delivery opt-in in Package manifests
	// and handshake descriptors. A Package that does not declare this reference
	// never receives a delivery endpoint or session.
	ReferenceName = "XALLET_RUNTIME_SECRET_DELIVERY"
	Capability    = "secret.runtime.delivery"
)

const (
	maxRequestIDBytes  = 256
	maxIdentifierBytes = 512
	maxSecretBytes     = 64 << 10
)

var environmentKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Reference is an opaque, one-time handle for one environment key. It never
// contains the secret value and is safe to carry through a normal typed
// Package request.
type Reference struct {
	EnvironmentKey string `json:"environmentKey"`
	Handle         string `json:"handle"`
}

func (reference Reference) Validate() error {
	if !environmentKeyPattern.MatchString(reference.EnvironmentKey) {
		return fmt.Errorf("secret delivery environment key %q is invalid", reference.EnvironmentKey)
	}
	if !validOpaque(reference.Handle) {
		return fmt.Errorf("secret delivery handle is required and bounded")
	}
	return nil
}

func ValidateReferences(references []Reference) error {
	seenKeys := make(map[string]struct{}, len(references))
	seenHandles := make(map[string]struct{}, len(references))
	for _, reference := range references {
		if err := reference.Validate(); err != nil {
			return err
		}
		if _, exists := seenKeys[reference.EnvironmentKey]; exists {
			return fmt.Errorf("secret delivery environment key %q is declared more than once", reference.EnvironmentKey)
		}
		if _, exists := seenHandles[reference.Handle]; exists {
			return fmt.Errorf("secret delivery handle is declared more than once")
		}
		seenKeys[reference.EnvironmentKey] = struct{}{}
		seenHandles[reference.Handle] = struct{}{}
	}
	return nil
}

// Request asks the host-only delivery endpoint to resolve exactly one opaque
// reference. The Session is a per-Package startup credential. It is checked
// against the handle's intended Package before the secret is released.
type Request struct {
	Protocol  string `json:"protocol"`
	RequestID string `json:"requestId"`
	PackageID string `json:"packageId"`
	Session   string `json:"session"`
	Handle    string `json:"handle"`
}

func NewRequest(requestID, packageID, session, handle string) Request {
	return Request{
		Protocol: Version, RequestID: strings.TrimSpace(requestID), PackageID: strings.TrimSpace(packageID),
		Session: strings.TrimSpace(session), Handle: strings.TrimSpace(handle),
	}
}

func (request Request) Validate() error {
	if request.Protocol != Version {
		return fmt.Errorf("unsupported secret delivery protocol %q", request.Protocol)
	}
	if !validIdentifier(request.RequestID, maxRequestIDBytes) {
		return fmt.Errorf("secret delivery request id is required and bounded")
	}
	if !validIdentifier(request.PackageID, maxIdentifierBytes) {
		return fmt.Errorf("secret delivery Package id is required and bounded")
	}
	if !validOpaque(request.Session) {
		return fmt.Errorf("secret delivery session is required and bounded")
	}
	if !validOpaque(request.Handle) {
		return fmt.Errorf("secret delivery handle is required and bounded")
	}
	return nil
}

// Response is emitted only by the dedicated host-local secret transport. Its
// Value must never be copied into plugin.Result, logs, audit records, public
// projections, or another normal protocol envelope.
type Response struct {
	Protocol  string `json:"protocol"`
	RequestID string `json:"requestId"`
	OK        bool   `json:"ok"`
	Value     string `json:"value,omitempty"`
	Error     string `json:"error,omitempty"`
}

func NewResponse(request Request, value string) Response {
	return Response{Protocol: Version, RequestID: request.RequestID, OK: true, Value: value}
}

func ErrorResponse(request Request, message string) Response {
	return Response{Protocol: Version, RequestID: request.RequestID, Error: strings.TrimSpace(message)}
}

func (response Response) Validate(request Request) error {
	if response.Protocol != Version {
		return fmt.Errorf("unsupported secret delivery response protocol %q", response.Protocol)
	}
	if response.RequestID != request.RequestID {
		return fmt.Errorf("secret delivery response request id does not match request")
	}
	if response.OK && response.Error != "" {
		return fmt.Errorf("successful secret delivery response contains an error")
	}
	if !response.OK && strings.TrimSpace(response.Error) == "" {
		return fmt.Errorf("failed secret delivery response is missing an error")
	}
	if len(response.Value) > maxSecretBytes {
		return fmt.Errorf("secret delivery response exceeds %d bytes", maxSecretBytes)
	}
	if !response.OK && response.Value != "" {
		return fmt.Errorf("failed secret delivery response contains a value")
	}
	return nil
}

func validIdentifier(value string, maximum int) bool {
	value = strings.TrimSpace(value)
	return value != "" && len(value) <= maximum && !strings.ContainsRune(value, '\x00')
}

func validOpaque(value string) bool {
	return validIdentifier(value, maxIdentifierBytes) && !strings.ContainsAny(value, " \t\r\n")
}
