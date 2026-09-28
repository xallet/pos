// Package interfaceprotocol defines the wire contract used when an HTTP
// Interface Package runs outside xalletd. It carries HTTP metadata only; the
// host remains responsible for authentication, CORS, approvals, and audit.
package interfaceprotocol

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

const Version = "xallet.interface.v1"

const (
	OperationHandleHTTP = "http.handle"
	OperationFacadeCall = "facade.call"
	MaxBodyBytes        = 8 << 20
	MaxPathBytes        = 8 << 10
	MaxRequestIDBytes   = 256
	MaxHeaderCount      = 128
	MaxHeaderValues     = 32
	MaxHeaderValueBytes = 16 << 10
)

// FacadeCall is the typed request an Interface Package sends back to the
// host for one product operation. The method names are versioned at the
// facade boundary; the payload is one public HTTP projection or input, never
// a kernel record, database command, or provider-native value.
type FacadeCall struct {
	Protocol    string          `json:"protocol"`
	RequestID   string          `json:"requestId"`
	InterfaceID string          `json:"interfaceId"`
	Method      string          `json:"method"`
	Payload     json.RawMessage `json:"payload,omitempty"`
	Deadline    time.Time       `json:"deadline,omitempty"`
}

// FacadeResponse is the bounded result returned by xalletd for a FacadeCall.
type FacadeResponse struct {
	Protocol  string          `json:"protocol"`
	RequestID string          `json:"requestId"`
	OK        bool            `json:"ok"`
	Payload   json.RawMessage `json:"payload,omitempty"`
	Error     string          `json:"error,omitempty"`
}

func NewFacadeCall(requestID, interfaceID, method string, payload []byte, deadline time.Time) FacadeCall {
	return FacadeCall{Protocol: Version, RequestID: strings.TrimSpace(requestID), InterfaceID: strings.TrimSpace(interfaceID), Method: strings.TrimSpace(method), Payload: append([]byte(nil), payload...), Deadline: deadline}
}

func NewFacadeResponse(call FacadeCall, payload []byte) FacadeResponse {
	return FacadeResponse{Protocol: Version, RequestID: call.RequestID, OK: true, Payload: append([]byte(nil), payload...)}
}

func ErrorFacadeResponse(call FacadeCall, err error) FacadeResponse {
	message := "Interface facade request failed"
	if err != nil && strings.TrimSpace(err.Error()) != "" {
		message = err.Error()
	}
	return FacadeResponse{Protocol: Version, RequestID: call.RequestID, Error: message}
}

func (call FacadeCall) Validate() error {
	if call.Protocol != Version {
		return fmt.Errorf("unsupported Interface protocol %q", call.Protocol)
	}
	if strings.TrimSpace(call.RequestID) == "" || len(call.RequestID) > MaxRequestIDBytes {
		return fmt.Errorf("Interface facade request id is required and bounded")
	}
	if strings.TrimSpace(call.InterfaceID) == "" {
		return fmt.Errorf("Interface facade id is required")
	}
	if strings.TrimSpace(call.Method) == "" || len(call.Method) > MaxPathBytes {
		return fmt.Errorf("Interface facade method is required and bounded")
	}
	if len(call.Payload) > MaxBodyBytes {
		return fmt.Errorf("Interface facade payload exceeds %d bytes", MaxBodyBytes)
	}
	return nil
}

func (response FacadeResponse) Validate(call FacadeCall) error {
	if response.Protocol != Version {
		return fmt.Errorf("unsupported Interface facade response protocol %q", response.Protocol)
	}
	if response.RequestID != call.RequestID {
		return fmt.Errorf("Interface facade response request id %q does not match %q", response.RequestID, call.RequestID)
	}
	if response.OK && response.Error != "" {
		return fmt.Errorf("successful Interface facade response contains an error")
	}
	if !response.OK && strings.TrimSpace(response.Error) == "" {
		return fmt.Errorf("failed Interface facade response is missing an error")
	}
	if len(response.Payload) > MaxBodyBytes {
		return fmt.Errorf("Interface facade response payload exceeds %d bytes", MaxBodyBytes)
	}
	return nil
}

// Request is the public request shape presented to an external Interface
// Package. Sensitive transport credentials are removed by the host before
// this value is created.
type Request struct {
	Protocol    string              `json:"protocol"`
	RequestID   string              `json:"requestId"`
	InterfaceID string              `json:"interfaceId"`
	Operation   string              `json:"operation"`
	Method      string              `json:"method"`
	Path        string              `json:"path"`
	Query       string              `json:"query,omitempty"`
	Headers     map[string][]string `json:"headers,omitempty"`
	Body        []byte              `json:"body,omitempty"`
	Deadline    time.Time           `json:"deadline,omitempty"`
}

// Response is the bounded HTTP response returned by an external Interface
// Package. It is deliberately not an http.Response so the process boundary
// cannot acquire a live socket or host request context.
type Response struct {
	Protocol  string              `json:"protocol"`
	RequestID string              `json:"requestId"`
	Status    int                 `json:"status"`
	Headers   map[string][]string `json:"headers,omitempty"`
	Body      []byte              `json:"body,omitempty"`
	Error     string              `json:"error,omitempty"`
}

func NewRequest(requestID, interfaceID string, request *http.Request, body []byte) Request {
	value := Request{
		Protocol:    Version,
		RequestID:   strings.TrimSpace(requestID),
		InterfaceID: strings.TrimSpace(interfaceID),
		Operation:   OperationHandleHTTP,
		Body:        append([]byte(nil), body...),
	}
	if request == nil {
		return value
	}
	value.Method = request.Method
	value.Path = request.URL.Path
	value.Query = request.URL.RawQuery
	value.Headers = cloneSafeHeaders(request.Header)
	if deadline, ok := request.Context().Deadline(); ok {
		value.Deadline = deadline
	}
	return value
}

func NewResponse(request Request, status int, headers map[string][]string, body []byte) Response {
	return Response{
		Protocol:  Version,
		RequestID: request.RequestID,
		Status:    status,
		Headers:   cloneSafeHeaders(headers),
		Body:      append([]byte(nil), body...),
	}
}

func ErrorResponse(request Request, err error) Response {
	message := "Interface Package request failed"
	if err != nil && strings.TrimSpace(err.Error()) != "" {
		message = err.Error()
	}
	return Response{Protocol: Version, RequestID: request.RequestID, Status: http.StatusBadGateway, Error: message}
}

func (request Request) Validate() error {
	if request.Protocol != Version {
		return fmt.Errorf("unsupported Interface protocol %q", request.Protocol)
	}
	if strings.TrimSpace(request.RequestID) == "" {
		return fmt.Errorf("Interface request id is required")
	}
	if len(request.RequestID) > MaxRequestIDBytes {
		return fmt.Errorf("Interface request id is too long")
	}
	if strings.TrimSpace(request.InterfaceID) == "" {
		return fmt.Errorf("Interface id is required")
	}
	if request.Operation != OperationHandleHTTP {
		return fmt.Errorf("unsupported Interface operation %q", request.Operation)
	}
	if !validMethod(request.Method) {
		return fmt.Errorf("invalid Interface HTTP method %q", request.Method)
	}
	if request.Path == "" || !strings.HasPrefix(request.Path, "/") || len(request.Path) > MaxPathBytes {
		return fmt.Errorf("Interface HTTP path must be an absolute bounded path")
	}
	if len(request.Body) > MaxBodyBytes {
		return fmt.Errorf("Interface request body exceeds %d bytes", MaxBodyBytes)
	}
	return validateHeaders(request.Headers)
}

func (response Response) Validate(request Request) error {
	if response.Protocol != Version {
		return fmt.Errorf("unsupported Interface response protocol %q", response.Protocol)
	}
	if response.RequestID != request.RequestID {
		return fmt.Errorf("Interface response request id %q does not match %q", response.RequestID, request.RequestID)
	}
	if response.Status < 100 || response.Status > 599 {
		return fmt.Errorf("invalid Interface HTTP response status %d", response.Status)
	}
	if response.Error != "" && response.Status < 400 {
		return fmt.Errorf("successful Interface response contains an error")
	}
	if len(response.Body) > MaxBodyBytes {
		return fmt.Errorf("Interface response body exceeds %d bytes", MaxBodyBytes)
	}
	return validateHeaders(response.Headers)
}

func cloneSafeHeaders(source map[string][]string) map[string][]string {
	if len(source) == 0 {
		return nil
	}
	result := make(map[string][]string, len(source))
	for name, values := range source {
		if sensitiveHeader(name) {
			continue
		}
		result[http.CanonicalHeaderKey(name)] = append([]string(nil), values...)
	}
	return result
}

func validateHeaders(headers map[string][]string) error {
	if len(headers) > MaxHeaderCount {
		return fmt.Errorf("Interface message contains too many headers")
	}
	for name, values := range headers {
		if strings.TrimSpace(name) == "" || http.CanonicalHeaderKey(name) == "" || sensitiveHeader(name) {
			return fmt.Errorf("Interface message contains an invalid or sensitive header")
		}
		if len(values) > MaxHeaderValues {
			return fmt.Errorf("Interface header %q contains too many values", name)
		}
		for _, value := range values {
			if len(value) > MaxHeaderValueBytes {
				return fmt.Errorf("Interface header %q is too large", name)
			}
		}
	}
	return nil
}

func validMethod(method string) bool {
	method = strings.TrimSpace(method)
	if method == "" {
		return false
	}
	for _, character := range method {
		if (character < 'A' || character > 'Z') && (character < 'a' || character > 'z') && character != '-' {
			return false
		}
	}
	return true
}

func sensitiveHeader(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "authorization", "proxy-authorization", "cookie", "set-cookie":
		return true
	default:
		return false
	}
}
