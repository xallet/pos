package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	displayinternal "github.com/akive/xallet/backend/internal/display"
	packageprotocol "github.com/akive/xallet/backend/protocol"
	displayprotocol "github.com/akive/xallet/backend/protocol/display"
	hostprotocol "github.com/akive/xallet/backend/protocol/host"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

const displayObserverPackageID = "xallet.io/display-observer"

const displayOrganizerPackageID = "xallet.io/display-organizer"

// ObserveHostDisplay asks the selected Organizer Package for normalized host
// display readiness. Interactive actions use the separate display Organizer
// action boundary below.
func (s *Supervisor) ObserveHostDisplay(ctx context.Context, observedAt time.Time) (HostRuntimeDisplay, error) {
	if s == nil || s.plugins == nil {
		return HostRuntimeDisplay{}, fmt.Errorf("display observer Package registry is unavailable")
	}
	manifest, invoker, ok := s.resolveObservedPackage("computer.display", packageprotocol.RoleOrganizer, displayObserverPackageID)
	if !ok {
		return HostRuntimeDisplay{}, fmt.Errorf("display observer Package is not installed")
	}
	packageID := manifest.ID
	identity, err := s.store.LocalIdentity()
	if err != nil {
		return HostRuntimeDisplay{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	request := displayprotocol.NewRequest("computer-display-observation:" + observedAt.UTC().Format(time.RFC3339Nano))
	payload, err := json.Marshal(request)
	if err != nil {
		return HostRuntimeDisplay{}, fmt.Errorf("encode display observation request: %w", err)
	}
	invocation := PluginInvocation{
		Operation: pluginprotocol.OperationObserve,
		Kind:      pluginprotocol.KindOrganizer,
		PackageID: packageID,
		NodeID:    identity.NodeID,
		Load:      Manifest{ID: request.RequestID, ItemID: packageID},
		Driver:    &Driver{Component: "display-observer"},
		Intent:    payload,
	}
	invocation, err = admitPackageInvocation(invocation, invoker, packageprotocol.RoleOrganizer)
	if err != nil {
		return HostRuntimeDisplay{}, err
	}
	result, err := invoker.Invoke(ctx, invocation)
	if err != nil {
		return HostRuntimeDisplay{}, err
	}
	if len(result.Payload) == 0 {
		return HostRuntimeDisplay{}, fmt.Errorf("display observer returned an empty response")
	}
	var response displayprotocol.Response
	if err := json.Unmarshal(result.Payload, &response); err != nil {
		return HostRuntimeDisplay{}, fmt.Errorf("decode display observation response: %w", err)
	}
	if response.Protocol != displayprotocol.Version || response.RequestID != request.RequestID {
		return HostRuntimeDisplay{}, fmt.Errorf("display observation response identity does not match request")
	}
	if !response.OK {
		return HostRuntimeDisplay{}, fmt.Errorf("display observer Package failed: %s", firstNonEmpty(response.Error, "observation failed"))
	}
	return HostRuntimeDisplay{
		Platform: response.Platform, Containerized: response.Containerized, Native: response.Native,
		Capabilities: uniqueSortedStrings(response.Capabilities),
		X11:          HostRuntimeDisplayX11{Available: response.X11.Available, Reason: response.X11.Reason},
		Wayland:      HostRuntimeDisplayWayland{Available: response.Wayland.Available, Reason: response.Wayland.Reason},
		Recording:    displayRecordingCapability(response.Recording), Reason: response.Reason,
	}, nil
}

func displayRecordingCapability(value displayprotocol.RecordingCapability) DisplayRecordingCapability {
	formats := make([]displayinternal.RecordingFormat, 0, len(value.Formats))
	for _, format := range value.Formats {
		switch strings.ToLower(strings.TrimSpace(format)) {
		case string(displayinternal.RecordingMP4):
			formats = append(formats, displayinternal.RecordingMP4)
		case string(displayinternal.RecordingWebM):
			formats = append(formats, displayinternal.RecordingWebM)
		}
	}
	return DisplayRecordingCapability{
		Status: DisplayRecordingStatus(strings.TrimSpace(value.Status)), EncoderAvailable: value.EncoderAvailable,
		CaptureAvailable: value.CaptureAvailable, Permission: value.Permission, Formats: formats,
		Message: value.Message, CheckedAt: value.CheckedAt,
	}
}

type packageNativeDisplayAdapter struct {
	plugin     PluginInvoker
	packageID  string
	nodeID     string
	supervisor *Supervisor
}

func newPackageNativeDisplayAdapter(plugin PluginInvoker, packageID, nodeID string, supervisor *Supervisor) NativeDisplayAdapter {
	if plugin == nil || strings.TrimSpace(packageID) == "" {
		return nil
	}
	return &packageNativeDisplayAdapter{plugin: plugin, packageID: packageID, nodeID: strings.TrimSpace(nodeID), supervisor: supervisor}
}

func (a *packageNativeDisplayAdapter) Open(ctx context.Context, spec displayinternal.SurfaceSpec) (NativeDisplaySession, error) {
	action := displayprotocol.Request{
		Protocol: displayprotocol.Version, RequestID: "display:open:" + spec.ID,
		Operation: displayprotocol.OperationSurfaceOpen, SurfaceID: spec.ID,
		Placement: string(spec.Placement), DisplayNumber: spec.DisplayNumber,
		Width: spec.Width, Height: spec.Height, Depth: spec.Depth,
		Acceleration: string(spec.Acceleration.Policy), Monitors: displayMonitors(spec.Monitors),
	}
	response, err := a.invoke(ctx, pluginprotocol.OperationApply, action)
	if err != nil {
		return NativeDisplaySession{}, err
	}
	if response.Surface == nil {
		return NativeDisplaySession{}, fmt.Errorf("display Organizer Package returned no surface")
	}
	surface := displaySurface(*response.Surface, spec)
	return NativeDisplaySession{
		Surface: surface,
		Capture: func(captureCtx context.Context) ([]byte, error) {
			value, invokeErr := a.invoke(captureCtx, pluginprotocol.OperationApply, displayprotocol.Request{
				Protocol: displayprotocol.Version, RequestID: "display:capture:" + spec.ID,
				Operation: displayprotocol.OperationSurfaceCapture, SurfaceID: spec.ID,
			})
			if invokeErr != nil {
				return nil, invokeErr
			}
			return value.Capture, nil
		},
		Input: func(inputCtx context.Context, input NativeDisplayInput) error {
			_, invokeErr := a.invoke(inputCtx, pluginprotocol.OperationApply, displayprotocol.Request{
				Protocol: displayprotocol.Version, RequestID: "display:input:" + spec.ID,
				Operation: displayprotocol.OperationSurfaceInput, SurfaceID: spec.ID,
				InputKind: input.Kind, Key: input.Key, Text: input.Text,
			})
			return invokeErr
		},
		Record: func(recordCtx context.Context, path string, format displayinternal.RecordingFormat) (func(context.Context) error, error) {
			started, startErr := a.invoke(recordCtx, pluginprotocol.OperationApply, displayprotocol.Request{
				Protocol: displayprotocol.Version, RequestID: "display:record:start:" + spec.ID,
				Operation: displayprotocol.OperationRecordStart, SurfaceID: spec.ID,
				OutputPath: path, Format: string(format),
			})
			if startErr != nil {
				return nil, startErr
			}
			recordingID := firstNonEmpty(started.RecordingID, path)
			return func(stopCtx context.Context) error {
				_, stopErr := a.invoke(stopCtx, pluginprotocol.OperationApply, displayprotocol.Request{
					Protocol: displayprotocol.Version, RequestID: "display:record:stop:" + spec.ID,
					Operation: displayprotocol.OperationRecordStop, SurfaceID: spec.ID,
					OutputPath: recordingID,
				})
				return stopErr
			}, nil
		},
		Close: func(closeCtx context.Context) error {
			_, closeErr := a.invoke(closeCtx, pluginprotocol.OperationRemove, displayprotocol.Request{
				Protocol: displayprotocol.Version, RequestID: "display:close:" + spec.ID,
				Operation: displayprotocol.OperationSurfaceClose, SurfaceID: spec.ID,
			})
			return closeErr
		},
	}, nil
}

func (a *packageNativeDisplayAdapter) OpenPermission(ctx context.Context, permission string) (string, error) {
	action := displayprotocol.Request{
		Protocol: displayprotocol.Version, RequestID: "display:permission:" + strings.TrimSpace(permission),
		Operation: displayprotocol.OperationPermissionOpen, Permission: permission,
	}
	response, err := a.invoke(ctx, pluginprotocol.OperationApply, action)
	if err != nil {
		return "", err
	}
	return response.Message, nil
}

// OpenDisplayPermission routes permission onboarding through the selected
// Display Organizer Package. The native settings opener remains available
// only while the runtime has no explicit composition.
func (s *Supervisor) OpenDisplayPermission(ctx context.Context, permission string) (string, error) {
	if s == nil {
		return "", fmt.Errorf("Display Organizer Package is unavailable")
	}
	s.reconcileMu.Lock()
	adapter := s.displayPackage
	allowFallback := s.allowDisplayFallback.Load()
	s.reconcileMu.Unlock()
	if adapter != nil {
		permissionAdapter, ok := adapter.(DisplayPermissionAdapter)
		if !ok {
			return "", fmt.Errorf("selected Display Organizer Package does not support permission onboarding")
		}
		return permissionAdapter.OpenPermission(ctx, permission)
	}
	if allowFallback {
		return hostPermissionOpener(ctx, permission)
	}
	return "", fmt.Errorf("Display Organizer Package is not selected")
}

func (a *packageNativeDisplayAdapter) invoke(ctx context.Context, operation string, action displayprotocol.Request) (displayprotocol.Response, error) {
	if err := action.ValidateAction(); err != nil {
		return displayprotocol.Response{}, err
	}
	payload, err := json.Marshal(action)
	if err != nil {
		return displayprotocol.Response{}, fmt.Errorf("encode display action: %w", err)
	}
	invocation := PluginInvocation{
		Operation: operation, Kind: pluginprotocol.KindOrganizer, PackageID: a.packageID, NodeID: a.nodeID,
		Load:   Manifest{ID: action.RequestID, ItemID: action.SurfaceID},
		Driver: &Driver{Component: "display-organizer"}, Intent: payload,
		CapabilityContext: displayHostCapabilityStrings(action),
	}
	invocation, err = admitPackageInvocation(invocation, a.plugin, packageprotocol.RoleOrganizer)
	if err != nil {
		return displayprotocol.Response{}, err
	}
	if len(invocation.CapabilityContext) > 0 {
		if a.supervisor == nil {
			return displayprotocol.Response{}, ErrHostCapabilityBrokerUnavailable
		}
		for _, capability := range displayHostCapabilities(action) {
			invocation, err = a.supervisor.enforceInvocationHostCapability(ctx, invocation, capability, func(value *hostprotocol.EnforcementRequest) {
				bindDisplayHostIntent(value, action, capability)
			})
			if err != nil {
				return displayprotocol.Response{}, err
			}
		}
	}
	result, err := a.plugin.Invoke(ctx, invocation)
	if err != nil {
		return displayprotocol.Response{}, err
	}
	if len(result.Payload) == 0 {
		return displayprotocol.Response{}, fmt.Errorf("display Organizer Package returned an empty response")
	}
	var response displayprotocol.Response
	if err := json.Unmarshal(result.Payload, &response); err != nil {
		return displayprotocol.Response{}, fmt.Errorf("decode display action response: %w", err)
	}
	if response.Protocol != displayprotocol.Version || response.RequestID != action.RequestID {
		return displayprotocol.Response{}, fmt.Errorf("display action response identity does not match request")
	}
	if !response.OK {
		return displayprotocol.Response{}, fmt.Errorf("display Organizer Package failed: %s", firstNonEmpty(response.Error, "action failed"))
	}
	return response, nil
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

func displayHostCapabilityStrings(action displayprotocol.Request) []string {
	capabilities := displayHostCapabilities(action)
	result := make([]string, len(capabilities))
	for index, capability := range capabilities {
		result[index] = string(capability)
	}
	return result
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

func displayMonitors(values []displayinternal.Monitor) []displayprotocol.Monitor {
	result := make([]displayprotocol.Monitor, len(values))
	for index, value := range values {
		result[index] = displayprotocol.Monitor{ID: value.ID, X: value.X, Y: value.Y, Width: value.Width, Height: value.Height, Scale: value.Scale, Transform: value.Transform, Primary: value.Primary}
	}
	return result
}

func displaySurface(value displayprotocol.Surface, spec displayinternal.SurfaceSpec) displayinternal.Surface {
	return displayinternal.Surface{
		ID: value.ID, Placement: displayinternal.SurfacePlacement(value.Placement), Backend: displayinternal.SurfaceBackend(value.Backend),
		Handles: cloneStringMap(value.Handles), Capabilities: append([]string(nil), value.Capabilities...),
		RequestedMonitors: append([]displayinternal.Monitor(nil), spec.Monitors...), Monitors: append([]displayinternal.Monitor(nil), spec.Monitors...),
		RequestedAcceleration: spec.Acceleration,
	}
}
