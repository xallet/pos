// Package adapterprotocol defines the small process boundary between xalletd
// and separately installed provider components.
package adapterprotocol

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

const Version = "xallet.adapter.v1"

const (
	OperationHandshake = "handshake"
	OperationDeploy    = "deploy"
	OperationRemove    = "remove"
	OperationObserve   = "observe"
)

// Request is intentionally declarative. Credentials stay in the component's
// inherited environment; they are never required to cross this JSON boundary.
type Request struct {
	Protocol      string   `json:"protocol"`
	RequestID     string   `json:"requestId"`
	Operation     string   `json:"operation"`
	Provider      string   `json:"provider"`
	Component     string   `json:"component,omitempty"`
	LoadID        string   `json:"loadId,omitempty"`
	ServiceID     string   `json:"serviceId,omitempty"`
	Project       string   `json:"project,omitempty"`
	WorkDir       string   `json:"workDir,omitempty"`
	Command       string   `json:"command,omitempty"`
	Args          []string `json:"args,omitempty"`
	RemoveCommand string   `json:"removeCommand,omitempty"`
	RemoveArgs    []string `json:"removeArgs,omitempty"`
}

type Result struct {
	Status   string `json:"status,omitempty"`
	Message  string `json:"message,omitempty"`
	Output   string `json:"output,omitempty"`
	NativeID string `json:"nativeId,omitempty"`
	Endpoint string `json:"endpoint,omitempty"`
}

type Response struct {
	Protocol  string  `json:"protocol"`
	RequestID string  `json:"requestId"`
	OK        bool    `json:"ok"`
	Error     string  `json:"error,omitempty"`
	Result    *Result `json:"result,omitempty"`
}

type Handler func(Request) Response

func NewResponse(request Request, result Result) Response {
	return Response{Protocol: Version, RequestID: request.RequestID, OK: true, Result: &result}
}

func ErrorResponse(request Request, err error) Response {
	return Response{Protocol: Version, RequestID: request.RequestID, Error: err.Error()}
}

// Serve handles one request per process. One-shot processes make component
// upgrades and isolation simple while retaining a Terraform-like provider
// boundary; a persistent transport can be added later without changing the
// request contract.
func Serve(in io.Reader, out io.Writer, handler Handler) error {
	var request Request
	if err := json.NewDecoder(in).Decode(&request); err != nil {
		return fmt.Errorf("decode adapter request: %w", err)
	}
	response := handler(request)
	if response.Protocol == "" {
		response.Protocol = Version
	}
	return json.NewEncoder(out).Encode(response)
}

func Validate(request Request) error {
	if request.Protocol != Version {
		return fmt.Errorf("unsupported adapter protocol %q", request.Protocol)
	}
	if strings.TrimSpace(request.Operation) == "" {
		return fmt.Errorf("adapter operation is required")
	}
	if strings.TrimSpace(request.Provider) == "" {
		return fmt.Errorf("adapter provider is required")
	}
	return nil
}
