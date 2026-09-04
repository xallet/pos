// Package filesystemorganizer is the standalone Organizer Package for
// host-local filesystem volume mechanics. xalletd owns logical volume state;
// this Package owns the native directory operations behind the IPC boundary.
package filesystemorganizer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	filesystemprotocol "github.com/akive/xallet/backend/protocol/filesystem"
	hostprotocol "github.com/akive/xallet/backend/protocol/host"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	"github.com/akive/xallet/backend/sdk/filesystemvolume"
	"github.com/akive/xallet/backend/sdk/hostpermit"
)

const (
	DefaultPluginID      = "xallet.io/filesystem-organizer"
	DefaultPluginVersion = "0.1.0"
)

type VolumeProvider interface {
	EnsureVolume(context.Context, string, map[string]string) error
	RemoveVolume(context.Context, string) error
}

type Config struct {
	PluginID string
	Version  string
	Provider VolumeProvider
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
	if config.Provider == nil {
		config.Provider = filesystemvolume.Provider{}
	}
	return Handler{config: config}
}

func (h Handler) Handle(request pluginprotocol.Request) pluginprotocol.Response {
	return h.HandleContext(context.Background(), request)
}

func (h Handler) HandleContext(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	if err := pluginprotocol.Validate(request); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	if request.Operation == pluginprotocol.OperationHandshake {
		return pluginprotocol.NewHandshakeResponse(request, h.descriptor())
	}
	if !strings.EqualFold(strings.TrimSpace(request.Plugin), h.config.PluginID) {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("filesystem Organizer Package received an unexpected plugin id"))
	}
	if request.Kind != "" && request.Kind != pluginprotocol.KindOrganizer {
		return pluginprotocol.ErrorResponse(request, errors.New("filesystem volume Package requires an Organizer invocation"))
	}
	switch request.Operation {
	case pluginprotocol.OperationHealth:
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "healthy", Message: "filesystem volume Organizer is ready"})
	case pluginprotocol.OperationApply, pluginprotocol.OperationRemove:
		return h.mutate(ctx, request)
	default:
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("unsupported filesystem volume operation %q", request.Operation))
	}
}

func (h Handler) descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: h.config.PluginID, Version: h.config.Version, Protocol: pluginprotocol.Version,
		Roles: []string{"organizer"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceAction, pluginprotocol.SurfaceObservation},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityRemove, pluginprotocol.CapabilityHealth},
		Provides:     []string{"filesystem.volume"}, Permissions: []string{"filesystem:write"},
		Requires: []pluginprotocol.Requirement{{PackageID: "xallet.io/host-broker", Capability: string(hostprotocol.CapabilityFilesystemWrite), Role: "organizer"}},
	}
}

func (h Handler) mutate(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	if ctx == nil {
		ctx = context.Background()
	}
	if !request.Deadline.IsZero() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, request.Deadline)
		defer cancel()
	}
	if len(request.Intent) == 0 {
		return pluginprotocol.ErrorResponse(request, errors.New("filesystem volume intent is required"))
	}
	var input filesystemprotocol.Request
	if err := json.Unmarshal(request.Intent, &input); err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("filesystem volume intent is invalid"))
	}
	if request.Operation == pluginprotocol.OperationApply {
		input.Operation = filesystemprotocol.OperationEnsureVolume
	} else {
		input.Operation = filesystemprotocol.OperationRemoveVolume
	}
	if err := input.Validate(); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	nativeOperation := "create"
	if input.Operation == filesystemprotocol.OperationRemoveVolume {
		nativeOperation = "remove"
	}
	nativePath, err := hostpermit.FilesystemTarget(request, hostprotocol.CapabilityFilesystemWrite, func(value *hostprotocol.EnforcementRequest) {
		value.Filesystem = &hostprotocol.FilesystemIntent{Operation: nativeOperation, Path: input.Path, Recursive: true}
	}, time.Now().UTC())
	if err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("filesystem volume Host permit is invalid"))
	}
	if input.Operation == filesystemprotocol.OperationEnsureVolume {
		err = h.config.Provider.EnsureVolume(ctx, nativePath, input.Labels)
	} else {
		err = h.config.Provider.RemoveVolume(ctx, nativePath)
	}
	if err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("filesystem volume operation failed"))
	}
	status := "removed"
	if input.Operation == filesystemprotocol.OperationEnsureVolume {
		status = "ensured"
	}
	response := filesystemprotocol.Response{
		Protocol: filesystemprotocol.Version, RequestID: input.RequestID, OK: true,
		Status: status,
	}
	payload, err := json.Marshal(response)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("filesystem volume response encoding failed"))
	}
	return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: response.Status, Payload: payload})
}
