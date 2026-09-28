// Package ocimanager is the standalone Manager Package for OCI Container
// lifecycle. It owns Docker, Podman, and Apple Container command mechanics;
// xalletd owns desired state, placement, identity, and authorization.
package ocimanager

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"

	packageprotocol "github.com/xallet/xallet/protocol"
	ociProtocol "github.com/xallet/xallet/protocol/oci"
	pluginprotocol "github.com/xallet/xallet/protocol/plugin"
	secretprotocol "github.com/xallet/xallet/protocol/secretdelivery"
	"github.com/xallet/xallet/sdk/ociruntime"
	secretdelivery "github.com/xallet/xallet/sdk/secretdelivery"
)

const (
	DefaultPluginID      = "xallet.io/oci-manager"
	DefaultPluginVersion = "0.1.0"
)

type CommandRunner = ociruntime.CommandRunner
type ExecCommandRunner = ociruntime.ExecCommandRunner

type Config struct {
	PluginID       string
	Version        string
	BinaryFor      func(string) string
	Runner         CommandRunner
	SecretResolver secretdelivery.Resolver
}

type Handler struct {
	config Config
}

func NewHandler(config Config) Handler {
	if strings.TrimSpace(config.PluginID) == "" {
		config.PluginID = DefaultPluginID
	}
	if strings.TrimSpace(config.Version) == "" {
		config.Version = DefaultPluginVersion
	}
	if config.BinaryFor == nil {
		config.BinaryFor = DefaultBinaryFor
	}
	if config.Runner == nil {
		config.Runner = ExecCommandRunner{}
	}
	if config.SecretResolver == nil {
		if resolver, err := secretdelivery.FromEnvironment(config.PluginID); err == nil {
			config.SecretResolver = resolver
		}
	}
	return Handler{config: config}
}

func DefaultBinaryFor(engineID string) string {
	switch strings.ToLower(strings.TrimSpace(engineID)) {
	case "docker":
		return "docker"
	case "podman":
		return "podman"
	case "apple-container":
		return "container"
	default:
		return ""
	}
}

func (h Handler) Handle(request pluginprotocol.Request) pluginprotocol.Response {
	return h.HandleContext(context.Background(), request)
}

// HandleContext preserves the Package transport context for persistent OCI
// Manager processes. The context is passed into engine commands so IPC
// deadlines and shutdown cancellation remain host-owned.
func (h Handler) HandleContext(parent context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	if err := pluginprotocol.Validate(request); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	if request.Operation == pluginprotocol.OperationHandshake {
		return pluginprotocol.NewHandshakeResponse(request, h.descriptor())
	}
	if !strings.EqualFold(strings.TrimSpace(request.Plugin), h.config.PluginID) {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("Package %q cannot handle %q", h.config.PluginID, request.Plugin))
	}
	if request.Kind != "" && request.Kind != pluginprotocol.KindManager {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("OCI Manager supports Manager operations, not %s", request.Kind))
	}
	if request.Operation == pluginprotocol.OperationHealth {
		return h.response(request, ociProtocol.Response{Protocol: ociProtocol.Version, RequestID: requestID(request), OK: true})
	}
	if request.Operation != pluginprotocol.OperationApply && request.Operation != pluginprotocol.OperationRemove && request.Operation != pluginprotocol.OperationObserve {
		return pluginprotocol.ErrorResponse(request, errors.New("OCI Manager supports apply, remove, observe, and health"))
	}
	var input ociProtocol.Request
	if err := json.Unmarshal(request.Intent, &input); err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("OCI Manager request payload is invalid"))
	}
	if err := input.Validate(); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	if input.ContainerID != request.ContainerID {
		return pluginprotocol.ErrorResponse(request, errors.New("OCI Manager Container identity does not match Package request"))
	}
	if len(input.SecretDeliveries) > 0 && !hasRuntimeSecretDeliveryReference(request) {
		return pluginprotocol.ErrorResponse(request, errors.New("OCI Manager request is not authorized for runtime secret delivery"))
	}
	if input.RequestID == "" {
		input.RequestID = requestID(request)
	}
	binary := h.config.BinaryFor(input.EngineID)
	if strings.TrimSpace(binary) == "" {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("OCI engine %q is unavailable", input.EngineID))
	}
	result, err := h.execute(parent, request, input, binary)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("OCI Manager operation failed"))
	}
	return h.response(request, result)
}

func (h Handler) descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: h.config.PluginID, Version: h.config.Version, Protocol: pluginprotocol.Version,
		Roles: []string{"manager"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindManager},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceAction, pluginprotocol.SurfaceObservation},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityRemove, pluginprotocol.CapabilityObserve, pluginprotocol.CapabilityHealth},
		Provides:     []string{"container.lifecycle", "container.create", "container.supervise", "oci.containers", "runtime.oci", "image.oci"},
		SecretRefs: []packageprotocol.SecretReference{{
			Name: secretprotocol.ReferenceName, Capability: secretprotocol.Capability,
		}},
		Permissions: []string{"process"},
	}
}

func (h Handler) response(request pluginprotocol.Request, value ociProtocol.Response) pluginprotocol.Response {
	payload, err := json.Marshal(value)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("OCI Manager response encoding failed"))
	}
	return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "ready", Payload: payload})
}

func (h Handler) execute(parent context.Context, request pluginprotocol.Request, input ociProtocol.Request, binary string) (ociProtocol.Response, error) {
	secrets, err := h.environmentSecrets(parent, input)
	if err != nil {
		return ociProtocol.Response{}, err
	}
	executor := ociruntime.New(ociruntime.Config{
		Runner: h.config.Runner,
		OS:     runtime.GOOS,
		Arch:   runtime.GOARCH,
	})
	return executor.Execute(parent, input, binary, secrets)
}

func (h Handler) environmentSecrets(ctx context.Context, input ociProtocol.Request) (map[string]string, error) {
	keys := []string{}
	if input.Instance != nil {
		keys = append(keys, input.Instance.SecretEnvironmentKeys...)
	}
	if input.PasswordEnvironmentKey != "" {
		keys = append(keys, input.PasswordEnvironmentKey)
	}
	secrets := make(map[string]string, len(keys))
	for _, key := range keys {
		if value, ok := os.LookupEnv(key); ok {
			secrets[key] = value
		}
	}
	if len(input.SecretDeliveries) == 0 {
		return secrets, nil
	}
	if h.config.SecretResolver == nil {
		return nil, errors.New("OCI Manager secret delivery is unavailable")
	}
	for _, reference := range input.SecretDeliveries {
		value, err := h.config.SecretResolver.Resolve(ctx, reference)
		if err != nil {
			return nil, errors.New("OCI Manager could not resolve an authorized secret delivery")
		}
		secrets[reference.EnvironmentKey] = value
	}
	return secrets, nil
}

func hasRuntimeSecretDeliveryReference(request pluginprotocol.Request) bool {
	for _, reference := range request.SecretRefs {
		if reference.Name == secretprotocol.ReferenceName && reference.Capability == secretprotocol.Capability {
			return true
		}
	}
	return false
}

func requestID(request pluginprotocol.Request) string {
	if strings.TrimSpace(request.RequestID) != "" {
		return request.RequestID
	}
	return "oci-manager"
}

func sortedKeys[T any](values map[string]T) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func createdNativeID(engineID string, output []byte, fallback string) string {
	if engineID != "docker" && engineID != "podman" {
		return fallback
	}
	value := strings.TrimSpace(string(output))
	if newline := strings.IndexByte(value, '\n'); newline >= 0 {
		value = strings.TrimSpace(value[:newline])
	}
	if len(value) < 12 {
		return fallback
	}
	for _, character := range value {
		if !((character >= '0' && character <= '9') || (character >= 'a' && character <= 'f')) {
			return fallback
		}
	}
	return value
}
