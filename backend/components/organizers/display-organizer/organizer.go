// Package displayorganizer is the stateful Organizer Package for interactive
// native display surfaces.
package displayorganizer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"

	displayprotocol "github.com/akive/xallet/backend/protocol/display"
	hostprotocol "github.com/akive/xallet/backend/protocol/host"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	"github.com/akive/xallet/backend/sdk/displayaction"
	"github.com/akive/xallet/backend/sdk/hostpermit"
	"github.com/akive/xallet/backend/sdk/permissionprobe"
)

const (
	DefaultPluginID      = "xallet.io/display-organizer"
	DefaultPluginVersion = "0.1.0"
)

type RunningCommand = displayaction.RunningCommand
type CommandRunner = displayaction.CommandRunner
type ExecCommandRunner = displayaction.ExecCommandRunner

type Config struct {
	PluginID string
	Version  string
	OS       string
	Runner   CommandRunner
}

type Handler struct {
	config   Config
	mu       sync.Mutex
	surfaces map[string]*surfaceSession
}

type surfaceSession struct {
	surface    displayprotocol.Surface
	recordings map[string]RunningCommand
}

func (h *Handler) actions() displayaction.Actions {
	return displayaction.New(displayaction.Config{OS: h.config.OS, Runner: h.config.Runner})
}

func NewHandler(config Config) *Handler {
	if strings.TrimSpace(config.PluginID) == "" {
		config.PluginID = DefaultPluginID
	}
	if strings.TrimSpace(config.Version) == "" {
		config.Version = DefaultPluginVersion
	}
	if strings.TrimSpace(config.OS) == "" {
		config.OS = runtime.GOOS
	}
	if config.Runner == nil {
		config.Runner = ExecCommandRunner{}
	}
	return &Handler{config: config, surfaces: map[string]*surfaceSession{}}
}

func (h *Handler) Handle(request pluginprotocol.Request) pluginprotocol.Response {
	return h.handle(context.Background(), request)
}

func (h *Handler) HandleContext(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	return h.handle(ctx, request)
}

func (h *Handler) handle(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	if err := pluginprotocol.Validate(request); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	if request.Operation == pluginprotocol.OperationHandshake {
		return pluginprotocol.NewHandshakeResponse(request, h.descriptor())
	}
	if !strings.EqualFold(strings.TrimSpace(request.Plugin), h.config.PluginID) {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("Package %q cannot handle %q", h.config.PluginID, request.Plugin))
	}
	if request.Kind != "" && request.Kind != pluginprotocol.KindOrganizer {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("display Organizer supports Organizer operations, not %s", request.Kind))
	}
	switch request.Operation {
	case pluginprotocol.OperationHealth:
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "healthy", Message: "display Organizer is ready"})
	case pluginprotocol.OperationApply:
		return h.apply(ctx, request)
	case pluginprotocol.OperationRemove:
		return h.remove(ctx, request)
	default:
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("unsupported display Organizer operation %q", request.Operation))
	}
}

func (h *Handler) descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: h.config.PluginID, Version: h.config.Version, Protocol: pluginprotocol.Version,
		Roles: []string{"organizer"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceAction, pluginprotocol.SurfaceObservation},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityRemove, pluginprotocol.CapabilityHealth},
		Provides:     []string{"display.surface.native", "display.permission"}, Permissions: []string{"display:capture", "display:input", "display:recording", "display:permission"},
		Requires: []pluginprotocol.Requirement{
			{PackageID: "xallet.io/host-broker", Capability: string(hostprotocol.CapabilityDisplayCapture), Role: "organizer"},
			{PackageID: "xallet.io/host-broker", Capability: string(hostprotocol.CapabilityDisplayInput), Role: "organizer"},
			{PackageID: "xallet.io/host-broker", Capability: string(hostprotocol.CapabilityDisplayRecord), Role: "organizer"},
			{PackageID: "xallet.io/host-broker", Capability: string(hostprotocol.CapabilityDisplayPermission), Role: "organizer"},
			{PackageID: "xallet.io/host-broker", Capability: string(hostprotocol.CapabilityFilesystemWrite), Role: "organizer"},
		},
	}
}

func (h *Handler) apply(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	var action displayprotocol.Request
	if err := json.Unmarshal(request.Intent, &action); err != nil {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("decode display action: %w", err))
	}
	if err := action.ValidateAction(); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	nativeOutputPath, err := validateDisplayHostPermits(request, action)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	var value displayprotocol.Response
	switch action.Operation {
	case displayprotocol.OperationSurfaceOpen:
		value, err = h.open(action)
	case displayprotocol.OperationSurfaceCapture:
		value, err = h.capture(ctx, action)
	case displayprotocol.OperationSurfaceInput:
		value, err = h.input(ctx, action)
	case displayprotocol.OperationRecordStart:
		value, err = h.recordStart(action, nativeOutputPath)
	case displayprotocol.OperationRecordStop:
		value, err = h.recordStop(action)
	case displayprotocol.OperationSurfaceClose:
		value, err = h.close(action)
	case displayprotocol.OperationPermissionOpen:
		value, err = h.openPermission(ctx, action)
	default:
		err = fmt.Errorf("unsupported display action %q", action.Operation)
	}
	if err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	return h.response(request, value)
}

func validateDisplayHostPermits(request pluginprotocol.Request, action displayprotocol.Request) (string, error) {
	capabilities := displayHostCapabilities(action)
	nativeOutputPath := ""
	for _, capability := range capabilities {
		bind := func(value *hostprotocol.EnforcementRequest) {
			bindDisplayHostIntent(value, action, capability)
		}
		if capability == hostprotocol.CapabilityFilesystemWrite {
			path, err := hostpermit.FilesystemTarget(request, capability, bind, time.Now().UTC())
			if err != nil {
				return "", errors.New("display Host permit is invalid")
			}
			nativeOutputPath = path
			continue
		}
		if err := hostpermit.Validate(request, capability, bind, time.Now().UTC()); err != nil {
			return "", errors.New("display Host permit is invalid")
		}
	}
	return nativeOutputPath, nil
}

func displayHostCapabilities(action displayprotocol.Request) []hostprotocol.Capability {
	switch action.Operation {
	case displayprotocol.OperationSurfaceCapture:
		return []hostprotocol.Capability{hostprotocol.CapabilityDisplayCapture}
	case displayprotocol.OperationSurfaceInput:
		return []hostprotocol.Capability{hostprotocol.CapabilityDisplayInput}
	case displayprotocol.OperationRecordStart:
		return []hostprotocol.Capability{hostprotocol.CapabilityDisplayRecord, hostprotocol.CapabilityFilesystemWrite}
	case displayprotocol.OperationRecordStop:
		return []hostprotocol.Capability{hostprotocol.CapabilityDisplayRecord}
	case displayprotocol.OperationPermissionOpen:
		return []hostprotocol.Capability{hostprotocol.CapabilityDisplayPermission}
	default:
		return nil
	}
}

func bindDisplayHostIntent(value *hostprotocol.EnforcementRequest, action displayprotocol.Request, capability hostprotocol.Capability) {
	if capability == hostprotocol.CapabilityFilesystemWrite {
		value.Filesystem = &hostprotocol.FilesystemIntent{Operation: "write", Path: action.OutputPath}
		return
	}
	operation := map[hostprotocol.Capability]string{
		hostprotocol.CapabilityDisplayCapture: "capture", hostprotocol.CapabilityDisplayInput: "input",
		hostprotocol.CapabilityDisplayRecord: "record", hostprotocol.CapabilityDisplayPermission: "permission",
	}[capability]
	value.Display = &hostprotocol.DisplayIntent{
		Operation: operation, SurfaceID: action.SurfaceID, InputKind: action.InputKind,
		Format: action.Format, Permission: action.Permission,
	}
}

func (h *Handler) openPermission(ctx context.Context, action displayprotocol.Request) (displayprotocol.Response, error) {
	result, err := permissionprobe.New(permissionprobe.Config{OS: h.config.OS, Runner: h.config.Runner}).Open(ctx, action.Permission)
	if err != nil {
		return displayprotocol.Response{}, err
	}
	return displayprotocol.Response{
		Protocol: displayprotocol.Version, RequestID: action.RequestID, OK: true,
		Completed: true, Permission: result.Permission, PermissionOpened: result.Opened,
		Message: result.Message,
	}, nil
}

func (h *Handler) remove(_ context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	var action displayprotocol.Request
	if err := json.Unmarshal(request.Intent, &action); err != nil {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("decode display close action: %w", err))
	}
	action.Operation = displayprotocol.OperationSurfaceClose
	if strings.TrimSpace(action.RequestID) == "" {
		action.RequestID = request.RequestID
	}
	value, err := h.close(action)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	return h.response(request, value)
}

func (h *Handler) open(action displayprotocol.Request) (displayprotocol.Response, error) {
	if action.Placement != "host-native" {
		return displayprotocol.Response{}, fmt.Errorf("display Organizer cannot open placement %q", action.Placement)
	}
	if err := h.actions().DesktopAvailable(); err != nil {
		return displayprotocol.Response{}, err
	}
	surface := displayprotocol.Surface{
		ID: action.SurfaceID, Placement: action.Placement, Backend: "native",
		RequestedMonitors: append([]displayprotocol.Monitor(nil), action.Monitors...),
		Monitors:          append([]displayprotocol.Monitor(nil), action.Monitors...),
		Capabilities:      []string{"display.surface", "display.surface.native", "display.surface.capture", "display.surface.input", "display.acceleration.software"},
		Handles: map[string]string{
			"native.capture": "/api/display/surfaces/" + action.SurfaceID + "/capture",
			"native.input":   "/api/display/surfaces/" + action.SurfaceID + "/input",
		},
		Acceleration: action.Acceleration,
	}
	h.mu.Lock()
	if previous := h.surfaces[action.SurfaceID]; previous != nil {
		h.mu.Unlock()
		return displayprotocol.Response{}, fmt.Errorf("display surface %s is already open", action.SurfaceID)
	}
	h.surfaces[action.SurfaceID] = &surfaceSession{surface: surface, recordings: map[string]RunningCommand{}}
	h.mu.Unlock()
	return displayprotocol.Response{Protocol: displayprotocol.Version, RequestID: action.RequestID, OK: true, Accepted: true, Completed: true, Surface: &surface, Message: "native display surface opened"}, nil
}

func (h *Handler) capture(ctx context.Context, action displayprotocol.Request) (displayprotocol.Response, error) {
	if _, err := h.session(action.SurfaceID); err != nil {
		return displayprotocol.Response{}, err
	}
	output, err := h.actions().Capture(ctx)
	if err != nil {
		return displayprotocol.Response{}, fmt.Errorf("native display capture failed")
	}
	return displayprotocol.Response{Protocol: displayprotocol.Version, RequestID: action.RequestID, OK: true, Completed: true, Capture: output}, nil
}

func (h *Handler) input(ctx context.Context, action displayprotocol.Request) (displayprotocol.Response, error) {
	if _, err := h.session(action.SurfaceID); err != nil {
		return displayprotocol.Response{}, err
	}
	if strings.TrimSpace(action.InputKind) == "" {
		return displayprotocol.Response{}, errors.New("native display input kind is required")
	}
	if err := h.actions().Input(ctx, displayaction.Input{Kind: action.InputKind, Key: action.Key, Text: action.Text}); err != nil {
		return displayprotocol.Response{}, fmt.Errorf("native display input failed")
	}
	return displayprotocol.Response{Protocol: displayprotocol.Version, RequestID: action.RequestID, OK: true, Completed: true}, nil
}

func (h *Handler) recordStart(action displayprotocol.Request, nativeOutputPath string) (displayprotocol.Response, error) {
	if _, err := h.session(action.SurfaceID); err != nil {
		return displayprotocol.Response{}, err
	}
	if strings.TrimSpace(action.OutputPath) == "" || (action.Format != "mp4" && action.Format != "webm") {
		return displayprotocol.Response{}, errors.New("native display recording requires an output path and supported format")
	}
	if strings.TrimSpace(nativeOutputPath) == "" {
		return displayprotocol.Response{}, errors.New("native display recording requires a permitted output path")
	}
	process, err := h.actions().StartRecording(nativeOutputPath, action.Format)
	if err != nil {
		return displayprotocol.Response{}, fmt.Errorf("start native display recording")
	}
	recordingID := action.OutputPath
	h.mu.Lock()
	session := h.surfaces[action.SurfaceID]
	if session == nil {
		h.mu.Unlock()
		_ = process.Kill()
		return displayprotocol.Response{}, fmt.Errorf("display surface %s is not open", action.SurfaceID)
	}
	if _, exists := session.recordings[recordingID]; exists {
		h.mu.Unlock()
		_ = process.Kill()
		return displayprotocol.Response{}, fmt.Errorf("display recording %s is already active", recordingID)
	}
	session.recordings[recordingID] = process
	h.mu.Unlock()
	return displayprotocol.Response{Protocol: displayprotocol.Version, RequestID: action.RequestID, OK: true, Accepted: true, RecordingID: recordingID}, nil
}

func (h *Handler) recordStop(action displayprotocol.Request) (displayprotocol.Response, error) {
	session, err := h.session(action.SurfaceID)
	if err != nil {
		return displayprotocol.Response{}, err
	}
	recordingID := action.OutputPath
	h.mu.Lock()
	process := session.recordings[recordingID]
	delete(session.recordings, recordingID)
	h.mu.Unlock()
	if process == nil {
		return displayprotocol.Response{}, fmt.Errorf("display recording %s was not found", recordingID)
	}
	if err := displayaction.StopRecording(context.Background(), process); err != nil {
		return displayprotocol.Response{}, fmt.Errorf("stop native display recording")
	}
	return displayprotocol.Response{Protocol: displayprotocol.Version, RequestID: action.RequestID, OK: true, Completed: true, RecordingID: recordingID}, nil
}

func (h *Handler) close(action displayprotocol.Request) (displayprotocol.Response, error) {
	h.mu.Lock()
	session := h.surfaces[action.SurfaceID]
	delete(h.surfaces, action.SurfaceID)
	h.mu.Unlock()
	if session == nil {
		return displayprotocol.Response{Protocol: displayprotocol.Version, RequestID: action.RequestID, OK: true, Completed: true}, nil
	}
	for id, process := range session.recordings {
		_ = process.Kill()
		_ = process.Wait()
		delete(session.recordings, id)
	}
	return displayprotocol.Response{Protocol: displayprotocol.Version, RequestID: action.RequestID, OK: true, Completed: true, Message: "native display surface closed"}, nil
}

func (h *Handler) session(id string) (*surfaceSession, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	session := h.surfaces[id]
	if session == nil {
		return nil, fmt.Errorf("display surface %s is not open", id)
	}
	return session, nil
}

func (h *Handler) response(request pluginprotocol.Request, value displayprotocol.Response) pluginprotocol.Response {
	payload, err := json.Marshal(value)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("display action response encoding failed"))
	}
	return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "completed", Payload: payload})
}
