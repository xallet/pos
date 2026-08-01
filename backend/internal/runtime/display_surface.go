package runtime

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/akive/xallet/backend/internal/display"
)

var displaySurfaceIDPattern = regexp.MustCompile(`[^a-z0-9.-]+`)

type displayWorkloadRuntime interface {
	Start(context.Context, Manifest) (State, error)
	Stop(context.Context, Manifest) (State, error)
}

type DisplaySurfaceRuntime struct {
	store     *Store
	workloads displayWorkloadRuntime
}

func NewDisplaySurfaceRuntime(store *Store, workloads displayWorkloadRuntime) *DisplaySurfaceRuntime {
	return &DisplaySurfaceRuntime{store: store, workloads: workloads}
}

type DisplaySurfaceHandle struct {
	Surface display.Surface
	close   func(context.Context) error
	once    sync.Once
	err     error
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
	if spec.Placement == display.SurfaceHostNative {
		return &DisplaySurfaceHandle{Surface: display.Surface{
			ID: spec.ID, Placement: spec.Placement, Backend: spec.Backend(),
			Environment:  map[string]string{},
			Monitors:     append([]display.Monitor(nil), spec.Monitors...),
			Capabilities: []string{"display.surface", "display.surface.native"},
		}}, nil
	}
	if r == nil || r.store == nil || r.workloads == nil {
		return nil, fmt.Errorf("display surface workload runtime is unavailable")
	}

	manifest, surface := displaySurfaceManifest(spec)
	if _, err := r.store.RegisterRuntimeManifest(manifest); err != nil {
		return nil, fmt.Errorf("register display surface workload: %w", err)
	}
	if _, err := r.workloads.Start(ctx, manifest); err != nil {
		return nil, fmt.Errorf("start display surface workload: %w", err)
	}
	return &DisplaySurfaceHandle{
		Surface: surface,
		close: func(closeCtx context.Context) error {
			_, err := r.workloads.Stop(closeCtx, manifest)
			return err
		},
	}, nil
}

func displaySurfaceManifest(spec display.SurfaceSpec) (Manifest, display.Surface) {
	id := displaySurfaceWorkloadID(spec.ID)
	displayValue := ":" + strconv.Itoa(spec.DisplayNumber)
	geometry := fmt.Sprintf("%dx%dx%d", spec.Width, spec.Height, spec.Depth)
	driver := &Driver{}
	surface := display.Surface{
		ID: spec.ID, Placement: spec.Placement, Backend: spec.Backend(), WorkloadID: id,
		Environment:  map[string]string{"DISPLAY": displayValue},
		Monitors:     append([]display.Monitor(nil), spec.Monitors...),
		Capabilities: []string{"display.surface", "display.surface.x11", "display.acceleration.software"},
	}
	serviceID := "display.surface.x11"
	name := "X11 Display Surface"

	switch spec.Placement {
	case display.SurfaceHostX11:
		driver.Kind = DriverProcess
		driver.Command = "Xvfb"
		driver.Args = []string{
			displayValue, "-screen", "0", geometry,
			"-ac", "+extension", "GLX", "+render", "-noreset",
		}
		driver.Detached = true
	case display.SurfaceOCIX11:
		driver.Kind = DriverOCI
		driver.Image = spec.OCIImage
		driver.Build = &ImageBuildSpec{
			Context: "infra/display/x11",
			File:    "Containerfile",
		}
		driver.Engine = EnginePlacement{
			Prefer: []EngineID{EngineDocker, EnginePodman, EngineAppleContainer},
		}
		driver.Environment = map[string]string{
			"DISPLAY_NUMBER": strconv.Itoa(spec.DisplayNumber),
			"GEOMETRY":       geometry,
			"VNC_PORT":       strconv.Itoa(5900 + spec.DisplayNumber),
		}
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
		driver.ContainerHealth = &ContainerHealthSpec{
			Command:         []string{"xdpyinfo", "-display", displayValue},
			IntervalSeconds: 5, TimeoutSeconds: 3, Retries: 10,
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
		serviceID = "display.surface.wayland"
		name = "Wayland Display Surface"
		runtimeVolume := id + "-wayland-runtime"
		driver.Kind = DriverOCI
		driver.Image = spec.OCIImage
		driver.Build = &ImageBuildSpec{
			Context: "infra/display/wayland",
			File:    "Containerfile",
		}
		driver.Engine = EnginePlacement{
			Prefer: []EngineID{EngineDocker, EnginePodman, EngineAppleContainer},
		}
		driver.Environment = map[string]string{
			"WAYLAND_DISPLAY": spec.WaylandDisplay,
			"XDG_RUNTIME_DIR": spec.RuntimeDirectory,
			"SURFACE_WIDTH":   strconv.Itoa(spec.Width),
			"SURFACE_HEIGHT":  strconv.Itoa(spec.Height),
		}
		driver.Volumes = []VolumeSpec{{
			Source: runtimeVolume, Target: spec.RuntimeDirectory,
			Type: "named", Lifecycle: "application",
		}}
		driver.ContainerHealth = &ContainerHealthSpec{
			Command:         []string{"wayland-info"},
			IntervalSeconds: 5, TimeoutSeconds: 3, Retries: 10,
		}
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
	}

	manifest := Manifest{
		ID: id, ServiceID: serviceID, Name: name,
		Version: "0.1.0", Category: "display-surface",
		Summary:      "Xallet-managed display surface for browser and native engines.",
		Capabilities: append([]string(nil), surface.Capabilities...),
		Hosts: map[HostKind]HostTarget{
			HostDesktop: {Enabled: true, Driver: driver},
		},
	}
	return manifest, surface
}

func displaySurfaceWorkloadID(id string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	id = strings.Trim(displaySurfaceIDPattern.ReplaceAllString(id, "-"), "-.")
	return "display-surface-" + id
}

func LaunchDisplayEngineOnSurface(
	ctx context.Context,
	provider *DisplayEngineProviderClient,
	surface display.Surface,
	request DisplayEngineLaunchRequest,
) (DisplayEngineInstance, error) {
	if provider == nil {
		return DisplayEngineInstance{}, fmt.Errorf("display engine provider is required")
	}
	if request.Environment == nil {
		request.Environment = map[string]string{}
	}
	for key, value := range surface.Environment {
		request.Environment[key] = value
	}
	return provider.Launch(ctx, request)
}
