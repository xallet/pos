// Package pluginprotocol defines the versioned process contract between
// xalletd and separately installed Xallet plugins.
package pluginprotocol

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

const Version = "xallet.plugin.v1"

type Kind string

const (
	// KindLayer is a live execution layer, such as a host process.
	KindLayer Kind = "layer"
	// KindManager identifies an app, installer, or engine that creates,
	// supervises, or provides runtime layers.
	KindManager     Kind = "manager"
	KindVirtualizer Kind = "virtualizer"
	KindContainer   Kind = "container"
	// KindPackage is retained for compatibility with early package-provider
	// manifests. Package records are managed artifacts; new package plugins
	// should advertise KindManager when they operate a package manager.
	KindPackage Kind = "package"
	KindNetwork Kind = "network"
	KindStorage Kind = "storage"
)

const (
	OperationHandshake = "handshake"
	OperationValidate  = "validate"
	OperationPlan      = "plan"
	OperationApply     = "apply"
	OperationObserve   = "observe"
	OperationUpdate    = "update"
	OperationRemove    = "remove"
	OperationHealth    = "health"
)

type Capability string

const (
	CapabilityValidate = "validate"
	CapabilityPlan     = "plan"
	CapabilityApply    = "apply"
	CapabilityObserve  = "observe"
	CapabilityUpdate   = "update"
	CapabilityRemove   = "remove"
	CapabilityHealth   = "health"
)

type Descriptor struct {
	ID           string   `json:"id"`
	Version      string   `json:"version"`
	Protocol     string   `json:"protocol"`
	Kinds        []Kind   `json:"kinds"`
	Capabilities []string `json:"capabilities"`
}

// Request carries intent and provider-neutral identity. Credentials remain in
// the plugin process environment or secret manager and never cross this wire.
type Request struct {
	Protocol      string   `json:"protocol"`
	RequestID     string   `json:"requestId"`
	Operation     string   `json:"operation"`
	Plugin        string   `json:"plugin,omitempty"`
	Provider      string   `json:"provider,omitempty"`
	Component     string   `json:"component,omitempty"`
	Kind          Kind     `json:"kind,omitempty"`
	PocketID      string   `json:"pocketId,omitempty"`
	ItemID        string   `json:"itemId,omitempty"`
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
	Protocol  string      `json:"protocol"`
	RequestID string      `json:"requestId"`
	OK        bool        `json:"ok"`
	Error     string      `json:"error,omitempty"`
	Plugin    *Descriptor `json:"plugin,omitempty"`
	Result    *Result     `json:"result,omitempty"`
}

type Handler func(Request) Response

func NewResponse(request Request, result Result) Response {
	return Response{Protocol: Version, RequestID: request.RequestID, OK: true, Result: &result}
}

func NewHandshakeResponse(request Request, descriptor Descriptor) Response {
	descriptor.Protocol = Version
	return Response{Protocol: Version, RequestID: request.RequestID, OK: true, Plugin: &descriptor}
}

func ErrorResponse(request Request, err error) Response {
	return Response{Protocol: Version, RequestID: request.RequestID, Error: err.Error()}
}

// Serve handles one request per process. The transport is deliberately small;
// the protocol can later move to a persistent socket without changing plugin
// lifecycle semantics.
func Serve(in io.Reader, out io.Writer, handler Handler) error {
	var request Request
	if err := json.NewDecoder(in).Decode(&request); err != nil {
		return fmt.Errorf("decode plugin request: %w", err)
	}
	response := handler(request)
	if response.Protocol == "" {
		response.Protocol = Version
	}
	return json.NewEncoder(out).Encode(response)
}

func Validate(request Request) error {
	if request.Protocol != Version {
		return fmt.Errorf("unsupported plugin protocol %q", request.Protocol)
	}
	if strings.TrimSpace(request.Operation) == "" {
		return fmt.Errorf("plugin operation is required")
	}
	if request.Operation != OperationHandshake && strings.TrimSpace(request.Plugin) == "" {
		return fmt.Errorf("plugin id is required")
	}
	return nil
}
