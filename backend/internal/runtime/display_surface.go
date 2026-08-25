package runtime

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/akive/xallet/backend/internal/display"
)

var displaySurfaceIDPattern = regexp.MustCompile(`[^a-z0-9.-]+`)

const (
	displaySurfaceHostX11ServiceID    = "xallet.display-surface.x11.host"
	displaySurfaceOCIX11ServiceID     = "xallet.display-surface.x11.oci"
	displaySurfaceOCIWaylandServiceID = "xallet.display-surface.wayland.oci"
	displayVNCGatewayServiceID        = "xallet.display-vnc-gateway.oci"
	displayGatewayHostAlias           = "host.xallet.internal"
)

type displayLoadRuntime interface {
	Start(context.Context, Manifest) (State, error)
	Stop(context.Context, Manifest) (State, error)
}

type DisplaySurfaceRuntime struct {
	store               *Store
	loads               displayLoadRuntime
	nativeMu            sync.RWMutex
	nativeAdapter       NativeDisplayAdapter
	allowNativeFallback bool
}

func NewDisplaySurfaceRuntime(store *Store, loads displayLoadRuntime) *DisplaySurfaceRuntime {
	return &DisplaySurfaceRuntime{store: store, loads: loads, allowNativeFallback: true}
}

func (r *DisplaySurfaceRuntime) SetNativeDisplayAdapter(adapter NativeDisplayAdapter) {
	if r == nil {
		return
	}
	r.nativeMu.Lock()
	r.nativeAdapter = adapter
	r.nativeMu.Unlock()
}

func (r *DisplaySurfaceRuntime) SetNativeDisplayFallback(enabled bool) {
	if r == nil {
		return
	}
	r.nativeMu.Lock()
	r.allowNativeFallback = enabled
	r.nativeMu.Unlock()
}

type DisplaySurfaceHandle struct {
	Surface display.Surface
	close   func(context.Context) error
	capture func(context.Context) ([]byte, error)
	input   func(context.Context, NativeDisplayInput) error
	record  func(context.Context, string, display.RecordingFormat) (func(context.Context) error, error)
	once    sync.Once
	err     error
}

func (h *DisplaySurfaceHandle) Capture(ctx context.Context) ([]byte, error) {
	if h == nil || h.capture == nil {
		return nil, fmt.Errorf("display surface does not support capture")
	}
	return h.capture(ctx)
}

func (h *DisplaySurfaceHandle) Input(ctx context.Context, input NativeDisplayInput) error {
	if h == nil || h.input == nil {
		return fmt.Errorf("display surface does not support input")
	}
	return h.input(ctx, input)
}

func (h *DisplaySurfaceHandle) Record(ctx context.Context, path string, format display.RecordingFormat) (func(context.Context) error, error) {
	if h == nil || h.record == nil {
		return nil, fmt.Errorf("display surface does not support recording")
	}
	return h.record(ctx, path, format)
}

func (h *DisplaySurfaceHandle) Close(ctx context.Context) error {
	if h == nil {
		return nil
	}
	h.once.Do(func() {
		if h.close != nil {
			h.err = h.close(ctx)
		}
	})
	return h.err
}

func (r *DisplaySurfaceRuntime) Open(
	ctx context.Context,
	spec display.SurfaceSpec,
) (*DisplaySurfaceHandle, error) {
	spec = spec.WithDefaults()
	if err := spec.Validate(); err != nil {
		return nil, err
	}
	if spec.Audio.Enabled() {
		return nil, fmt.Errorf("display audio requires OCI display-session composition")
	}
	if spec.Placement == display.SurfaceHostNative {
		adapter, allowFallback := NativeDisplayAdapter(nil), true
		if r != nil {
			r.nativeMu.RLock()
			adapter, allowFallback = r.nativeAdapter, r.allowNativeFallback
			r.nativeMu.RUnlock()
		}
		if adapter == nil && allowFallback {
			adapter = nativeDisplayAdapterFactory()
		}
		if adapter == nil {
			return nil, fmt.Errorf("native display Organizer Package is not selected")
		}
		session, err := adapter.Open(ctx, spec)
		if err != nil {
			return nil, fmt.Errorf("open native display surface: %w", err)
		}
		return &DisplaySurfaceHandle{
			Surface: session.Surface,
			close:   session.Close, capture: session.Capture, input: session.Input, record: session.Record,
		}, nil
	}
	if r == nil || r.store == nil || r.loads == nil {
		return nil, fmt.Errorf("display surface load runtime is unavailable")
	}
	if spec.Placement == display.SurfaceVirtualizer {
		return r.openVirtualizerSurface(ctx, spec)
	}

	manifest, surface, err := displaySurfaceManifest(r.store.catalog, spec)
	if err != nil {
		return nil, err
	}
	if _, err := r.store.RegisterRuntimeManifest(manifest); err != nil {
		return nil, fmt.Errorf("register display surface load: %w", err)
	}
	if _, err := r.loads.Start(ctx, manifest); err != nil {
		return nil, fmt.Errorf("start display surface load: %w", err)
	}
	return &DisplaySurfaceHandle{
		Surface: surface,
		close: func(closeCtx context.Context) error {
			_, err := r.loads.Stop(closeCtx, manifest)
			return err
		},
	}, nil
}

// openVirtualizerSurface binds a live virtualizer Load to an Xallet-owned
// authenticated WebSocket gateway. It deliberately never starts or stops the
// virtualizer: the gateway is a viewer attachment, not the guest's owner.
func (r *DisplaySurfaceRuntime) openVirtualizerSurface(
	ctx context.Context,
	spec display.SurfaceSpec,
) (*DisplaySurfaceHandle, error) {
	virtualizer, found := r.store.GetRuntimeManifest(spec.VirtualizerLoad)
	if !found {
		return nil, fmt.Errorf("virtualizer Load %q was not found", spec.VirtualizerLoad)
	}
	state, found := r.store.Get(spec.VirtualizerLoad)
	if !found || state.Status != StatusRunning {
		return nil, fmt.Errorf("virtualizer Load %q must be running before opening its display", spec.VirtualizerLoad)
	}
	target, found := virtualizer.Hosts[state.Host]
	if !found || !target.Enabled || target.Driver == nil || target.Driver.Kind != DriverVirtualMachine {
		return nil, fmt.Errorf("Load %q is not a local virtual-machine Load", spec.VirtualizerLoad)
	}
	transport, err := VMDisplayTransport(VMSpec{
		Graphics:  target.Driver.Graphics,
		Endpoints: cloneEndpointSpecs(target.Driver.Endpoints),
	}, displayGatewayHostAlias)
	if err != nil {
		return nil, fmt.Errorf("resolve virtualizer display transport: %w", err)
	}
	gateway, driver, err := resolveVirtualizerGatewayDriver(r.store.catalog, spec.GatewayLoad, transport.Kind)
	if err != nil {
		return nil, err
	}
	upstream, err := displayTransportUpstream(transport.URL)
	if err != nil {
		return nil, err
	}
	driver.Environment = mergeDisplayEnvironment(driver.Environment, map[string]string{
		"XALLET_DISPLAY_UPSTREAM": upstream,
	})
	driver.RunArgs = append(driver.RunArgs, "--add-host", displayGatewayHostAlias+":host-gateway")
	if driver.Secrets == nil {
		driver.Secrets = map[string]SecretReference{}
	}
	driver.Secrets["XALLET_VNC_GATEWAY_TOKEN"] = SecretReference{
		Environment: spec.GatewayTokenEnvironment, Required: true,
	}
	endpointName := displayGatewayEndpointName(transport.Kind)
	endpoint := driver.Endpoints["vnc-websocket"]
	endpoint.Capability = displayGatewayCapability(transport.Kind)
	endpoint.Target = 6080
	endpoint.Published = spec.GatewayPort
	endpoint.Protocol = "ws"
	endpoint.Visibility = "private"
	driver.Endpoints = map[string]EndpointSpec{endpointName: endpoint}

	gatewayLoad := displayVirtualizerGatewayLoadID(spec.ID)
	manifest := Manifest{
		ID: gatewayLoad, ServiceID: gateway.ServiceID, Name: gateway.Name,
		Version: gateway.Version, Summary: gateway.Summary, Category: gateway.Category,
		Capabilities: append([]string(nil), gateway.Capabilities...),
		Hosts:        map[HostKind]HostTarget{state.Host: {Enabled: true, Driver: driver}},
	}
	if _, err := r.store.RegisterRuntimeManifest(manifest); err != nil {
		return nil, fmt.Errorf("register virtualizer display gateway: %w", err)
	}
	if _, err := r.loads.Start(ctx, manifest); err != nil {
		return nil, fmt.Errorf("start virtualizer display gateway: %w", err)
	}

	connectHost := strings.TrimSpace(spec.ConnectHost)
	if connectHost == "" {
		connectHost = "127.0.0.1"
	}
	transportName := string(transport.Kind)
	surface := display.Surface{
		ID: spec.ID, Placement: spec.Placement, Backend: display.SurfaceBackendVirtualizer,
		LoadID: spec.VirtualizerLoad,
		Endpoints: []display.Endpoint{{
			Name: endpointName, Protocol: transportName + ".websocket",
			URL:        fmt.Sprintf("ws://%s:%d/v1/%s", connectHost, spec.GatewayPort, transportName),
			Visibility: "private",
		}},
		Handles: map[string]string{
			"virtualizer.load":   spec.VirtualizerLoad,
			"gateway.load":       gatewayLoad,
			"transport.upstream": transport.URL,
		},
		RequestedMonitors:     append([]display.Monitor(nil), spec.Monitors...),
		Monitors:              append([]display.Monitor(nil), spec.Monitors...),
		RequestedAcceleration: spec.Acceleration,
		Capabilities: append([]string{
			"display.surface", "display.surface.virtualizer",
			"display.transport." + transportName + ".private",
			displayGatewayCapability(transport.Kind),
		}, gateway.Capabilities...),
	}
	return &DisplaySurfaceHandle{
		Surface: surface,
		close: func(closeCtx context.Context) error {
			_, err := r.loads.Stop(closeCtx, manifest)
			return err
		},
	}, nil
}

func resolveVirtualizerGatewayDriver(catalog Catalog, serviceID string, transport display.TransportKind) (Manifest, *Driver, error) {
	if strings.TrimSpace(serviceID) == "" {
		serviceID = displayVNCGatewayServiceID
	}
	service, driver, err := resolveDisplayServiceDriver(catalog, serviceID)
	if err != nil {
		return Manifest{}, nil, err
	}
	if driver.Kind != DriverOCI {
		return Manifest{}, nil, fmt.Errorf("display gateway service %q must use an OCI runner", serviceID)
	}
	if !slices.Contains(service.Capabilities, displayGatewayCapability(transport)) {
		return Manifest{}, nil, fmt.Errorf("display gateway service %q does not support %s", serviceID, transport)
	}
	return service, driver, nil
}

func displayGatewayCapability(transport display.TransportKind) string {
	return "display.transport." + string(transport) + ".websocket.authenticated"
}

func displayGatewayEndpointName(transport display.TransportKind) string {
	return string(transport) + "-websocket"
}

func displayTransportUpstream(value string) (string, error) {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" {
		return "", fmt.Errorf("invalid virtualizer display transport %q", value)
	}
	return parsed.Host, nil
}

func displaySurfaceManifest(catalog Catalog, spec display.SurfaceSpec) (Manifest, display.Surface, error) {
	id := displaySurfaceLoadID(spec.ID)
	displayValue := ":" + strconv.Itoa(spec.DisplayNumber)
	geometry := fmt.Sprintf("%dx%dx%d", spec.Width, spec.Height, spec.Depth)
	serviceID := displaySurfaceHostX11ServiceID
	if spec.Placement == display.SurfaceOCIX11 {
		serviceID = displaySurfaceOCIX11ServiceID
	}
	if spec.Placement == display.SurfaceOCIWayland {
		serviceID = displaySurfaceOCIWaylandServiceID
	}
	service, driver, err := resolveDisplayServiceDriver(catalog, serviceID)
	if err != nil {
		return Manifest{}, display.Surface{}, err
	}
	surface := display.Surface{
		ID: spec.ID, Placement: spec.Placement, Backend: spec.Backend(), LoadID: id,
		Environment:           map[string]string{"DISPLAY": displayValue},
		RequestedMonitors:     append([]display.Monitor(nil), spec.Monitors...),
		Monitors:              append([]display.Monitor(nil), spec.Monitors...),
		RequestedAcceleration: spec.Acceleration,
		Capabilities:          append([]string(nil), service.Capabilities...),
	}
	surface.Capabilities = append(surface.Capabilities, "display.acceleration.software")
	if len(spec.Monitors) > 1 {
		surface.Capabilities = append(surface.Capabilities, "display.surface.multi-monitor")
	}
	switch spec.Placement {
	case display.SurfaceHostX11:
		driver.Environment = mergeDisplayEnvironment(driver.Environment, map[string]string{
			"DISPLAY_NUMBER": strconv.Itoa(spec.DisplayNumber),
			"GEOMETRY":       geometry,
			"MONITOR_LAYOUT": displayMonitorLayout(spec.Monitors),
		})
	case display.SurfaceOCIX11:
		if spec.OCIImage != "" {
			driver.Image = spec.OCIImage
		}
		driver.Environment = mergeDisplayEnvironment(driver.Environment, map[string]string{
			"DISPLAY_NUMBER": strconv.Itoa(spec.DisplayNumber),
			"GEOMETRY":       geometry,
			"MONITOR_LAYOUT": displayMonitorLayout(spec.Monitors),
			"VNC_PORT":       strconv.Itoa(5900 + spec.DisplayNumber),
		})
		driver.Endpoints = map[string]EndpointSpec{
			"x11": {
				Target: 6000 + spec.DisplayNumber, Published: spec.X11Port,
				Protocol: "tcp", Visibility: "private",
			},
			"vnc": {
				Target: 5900 + spec.DisplayNumber, Published: spec.VNCPort,
				Protocol: "tcp", Visibility: "private",
			},
		}
		connectHost := strings.TrimSpace(spec.ConnectHost)
		if connectHost == "" {
			connectHost = "127.0.0.1"
		}
		surface.Environment["DISPLAY"] = connectHost + ":" + strconv.Itoa(spec.DisplayNumber)
		surface.Endpoints = []display.Endpoint{
			{Name: "x11", Protocol: "x11", URL: fmt.Sprintf("tcp://%s:%d", connectHost, spec.X11Port), Visibility: "private"},
			{Name: "vnc", Protocol: "vnc", URL: fmt.Sprintf("vnc://%s:%d", connectHost, spec.VNCPort), Visibility: "private"},
		}
		surface.Capabilities = append(surface.Capabilities, "display.transport.vnc.private")
	case display.SurfaceOCIWayland:
		runtimeVolume := id + "-wayland-runtime"
		if spec.OCIImage != "" {
			driver.Image = spec.OCIImage
		}
		driver.Environment = mergeDisplayEnvironment(driver.Environment, map[string]string{
			"WAYLAND_DISPLAY": spec.WaylandDisplay,
			"XDG_RUNTIME_DIR": spec.RuntimeDirectory,
			"SURFACE_WIDTH":   strconv.Itoa(spec.Width),
			"SURFACE_HEIGHT":  strconv.Itoa(spec.Height),
			"MONITOR_LAYOUT":  displayMonitorLayout(spec.Monitors),
		})
		driver.Volumes = []VolumeSpec{{
			Source: runtimeVolume, Target: spec.RuntimeDirectory,
			Type: "named", Lifecycle: "application",
		}}
		surface.Environment = map[string]string{
			"WAYLAND_DISPLAY": spec.WaylandDisplay,
			"XDG_RUNTIME_DIR": spec.RuntimeDirectory,
		}
		surface.Handles = map[string]string{
			"wayland.runtime.volume":    runtimeVolume,
			"wayland.runtime.directory": spec.RuntimeDirectory,
			"wayland.socket":            spec.WaylandDisplay,
		}
		surface.Capabilities = []string{
			"display.surface", "display.surface.wayland", "display.acceleration.software",
			"display.handle.wayland-socket-volume",
		}
		if len(spec.Monitors) > 1 {
			surface.Capabilities = append(surface.Capabilities, "display.surface.multi-monitor")
		}
	}

	manifest := Manifest{
		ID: id, ServiceID: service.ServiceID, Name: service.Name,
		Version: service.Version, Category: service.Category,
		Summary:      service.Summary,
		Capabilities: append([]string(nil), surface.Capabilities...),
		Hosts: map[HostKind]HostTarget{
			HostDesktop: {Enabled: true, Driver: driver},
		},
	}
	return manifest, surface, nil
}

func resolveDisplayServiceDriver(catalog Catalog, serviceID string) (Manifest, *Driver, error) {
	service, found := catalog.GetByServiceID(serviceID)
	if !found {
		return Manifest{}, nil, fmt.Errorf("display service %q is not available from the registry", serviceID)
	}
	target, found := service.Hosts[HostDesktop]
	if !found || !target.Enabled || target.Driver == nil {
		return Manifest{}, nil, fmt.Errorf("display service %q has no enabled desktop runner", serviceID)
	}
	driver := cloneDisplayDriver(*target.Driver)
	return service, &driver, nil
}

func cloneDisplayDriver(value Driver) Driver {
	value.Args = append([]string(nil), value.Args...)
	value.Environment = cloneStringMap(value.Environment)
	value.Build = cloneImageBuildSpec(value.Build)
	value.Engine = cloneEnginePlacement(value.Engine)
	value.Endpoints = cloneEndpointSpecs(value.Endpoints)
	value.Volumes = append([]VolumeSpec(nil), value.Volumes...)
	value.Secrets = cloneSecretReferences(value.Secrets)
	value.Networks = append([]string(nil), value.Networks...)
	value.Devices = append([]DeviceSpec(nil), value.Devices...)
	value.RunArgs = append([]string(nil), value.RunArgs...)
	value.ContainerHealth = cloneContainerHealthSpec(value.ContainerHealth)
	return value
}

func mergeDisplayEnvironment(base, values map[string]string) map[string]string {
	result := cloneStringMap(base)
	if result == nil {
		result = map[string]string{}
	}
	for key, value := range values {
		result[key] = value
	}
	return result
}

func displayMonitorLayout(monitors []display.Monitor) string {
	lines := make([]string, 0, len(monitors))
	for _, monitor := range monitors {
		lines = append(lines, strings.Join([]string{
			monitor.ID,
			strconv.Itoa(monitor.X), strconv.Itoa(monitor.Y),
			strconv.Itoa(monitor.Width), strconv.Itoa(monitor.Height),
			strconv.FormatFloat(monitor.Scale, 'f', -1, 64),
			monitor.Transform, strconv.FormatBool(monitor.Primary),
		}, ","))
	}
	return strings.Join(lines, "\n")
}

func displaySurfaceLoadID(id string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	id = strings.Trim(displaySurfaceIDPattern.ReplaceAllString(id, "-"), "-.")
	return "display-surface-" + id
}

func displayVirtualizerGatewayLoadID(id string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	id = strings.Trim(displaySurfaceIDPattern.ReplaceAllString(id, "-"), "-.")
	return "display-gateway-" + id
}

func ConnectDisplayEngineToTarget(
	ctx context.Context,
	provider DisplayEngineProvider,
	target DisplayInteractionTarget,
	request DisplayEngineConnectRequest,
) (DisplayEngineInstance, error) {
	if provider == nil {
		return DisplayEngineInstance{}, fmt.Errorf("display engine provider is required")
	}
	request.Target = target
	return provider.Connect(ctx, request)
}
