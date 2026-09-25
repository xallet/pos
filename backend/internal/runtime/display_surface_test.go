package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/akive/xallet/backend/internal/display"
)

type fakeDisplayLoads struct {
	started []Manifest
	stopped []Manifest
}

func displaySurfaceTestCatalog() Catalog {
	return NewCatalog([]Manifest{
		{
			ID: displaySurfaceHostX11ServiceID, ServiceID: displaySurfaceHostX11ServiceID,
			Name: "Host X11 Display Surface", Version: "0.1.0", Category: "display-surface",
			Capabilities: []string{"display.surface", "display.surface.x11", "display.surface.host.x11"},
			Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{
				Kind: DriverProcess, Command: "sh", Args: []string{"infra/image/x11/host-entrypoint.sh"}, Detached: true,
			}}},
		},
		{
			ID: displaySurfaceOCIX11ServiceID, ServiceID: displaySurfaceOCIX11ServiceID,
			Name: "OCI X11 Display Surface", Version: "0.1.0", Category: "display-surface",
			Capabilities: []string{"display.surface", "display.surface.x11", "display.surface.oci.x11"},
			Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{
				Kind: DriverOCI, Image: "xallet/display-x11:local", Build: &ImageBuildSpec{Context: ".", File: "infra/image/x11/Containerfile"},
				Engine: EnginePlacement{Prefer: []EngineID{EngineDocker}},
			}}},
		},
		{
			ID: displaySurfaceOCIWaylandServiceID, ServiceID: displaySurfaceOCIWaylandServiceID,
			Name: "OCI Wayland Display Surface", Version: "0.1.0", Category: "display-surface",
			Capabilities: []string{"display.surface", "display.surface.wayland", "display.surface.oci.wayland", "display.handle.wayland-socket-volume"},
			Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{
				Kind: DriverOCI, Image: "xallet/display-wayland:local", Build: &ImageBuildSpec{Context: ".", File: "infra/image/wayland/Containerfile"},
				Engine: EnginePlacement{Prefer: []EngineID{EngineDocker}},
			}}},
		},
		{
			ID: displayVNCGatewayServiceID, ServiceID: displayVNCGatewayServiceID,
			Name: "OCI Display Gateway", Version: "0.1.0", Category: "display-gateway",
			Capabilities: []string{
				"display.transport.vnc.websocket.authenticated",
				"display.transport.rdp.websocket.authenticated",
				"display.transport.spice.websocket.authenticated",
			},
			Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{
				Kind: DriverOCI, Image: "xallet/vnc-gateway:local", Build: &ImageBuildSpec{Context: ".", File: "infra/image/vnc-gateway/Containerfile"},
				Engine:    EnginePlacement{Prefer: []EngineID{EngineDocker}},
				Endpoints: map[string]EndpointSpec{"vnc-websocket": {Target: 6080, Protocol: "ws", Visibility: "private"}},
			}}},
		},
	})
}

func (f *fakeDisplayLoads) Start(_ context.Context, manifest Manifest) (State, error) {
	f.started = append(f.started, manifest)
	return State{LoadID: manifest.ID, Status: StatusRunning}, nil
}

func (f *fakeDisplayLoads) Stop(_ context.Context, manifest Manifest) (State, error) {
	f.stopped = append(f.stopped, manifest)
	return State{LoadID: manifest.ID, Status: StatusStopped}, nil
}

func TestDisplaySurfaceRuntimeHostNative(t *testing.T) {
	t.Parallel()

	handle, err := (*DisplaySurfaceRuntime)(nil).Open(
		context.Background(),
		display.SurfaceSpec{ID: "native", Placement: display.SurfaceHostNative},
	)
	if err != nil {
		t.Fatal(err)
	}
	if handle.Surface.LoadID != "" || len(handle.Surface.Environment) != 0 {
		t.Fatalf("native surface = %#v", handle.Surface)
	}
}

func TestDisplaySurfaceRuntimeHostX11(t *testing.T) {
	t.Parallel()

	loads := &fakeDisplayLoads{}
	runtime := NewDisplaySurfaceRuntime(
		NewStore(HostDesktop, displaySurfaceTestCatalog()),
		loads,
	)
	handle, err := runtime.Open(context.Background(), display.SurfaceSpec{
		ID: "browser-desk", Placement: display.SurfaceHostX11,
		DisplayNumber: 42, Width: 1280, Height: 720, Depth: 24,
	})
	if err != nil {
		t.Fatal(err)
	}
	if handle.Surface.Environment["DISPLAY"] != ":42" {
		t.Fatalf("surface = %#v", handle.Surface)
	}
	driver := loads.started[0].Hosts[HostDesktop].Driver
	if driver.Kind != DriverProcess || driver.Command != "sh" ||
		!strings.Contains(strings.Join(driver.Args, " "), "infra/image/x11/host-entrypoint.sh") ||
		driver.Environment["GEOMETRY"] != "1280x720x24" {
		t.Fatalf("host X11 driver = %#v", driver)
	}
	if err := handle.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := handle.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(loads.stopped) != 1 {
		t.Fatalf("stop calls = %d", len(loads.stopped))
	}
}

func TestDisplaySurfaceRuntimeOCIX11(t *testing.T) {
	t.Parallel()

	loads := &fakeDisplayLoads{}
	runtime := NewDisplaySurfaceRuntime(
		NewStore(HostDesktop, displaySurfaceTestCatalog()),
		loads,
	)
	handle, err := runtime.Open(context.Background(), display.SurfaceSpec{
		ID: "container-browser", Placement: display.SurfaceOCIX11,
		ConnectHost: "host.docker.internal",
	})
	if err != nil {
		t.Fatal(err)
	}
	driver := loads.started[0].Hosts[HostDesktop].Driver
	if driver.Kind != DriverOCI || driver.Build == nil ||
		driver.Build.Context != "." || driver.Build.File != "infra/image/x11/Containerfile" ||
		driver.Endpoints["x11"].Published != 6099 ||
		driver.Endpoints["vnc"].Published != 5999 {
		t.Fatalf("OCI X11 driver = %#v", driver)
	}
	if got := handle.Surface.Environment["DISPLAY"]; got != "host.docker.internal:99" {
		t.Fatalf("DISPLAY = %q", got)
	}
	application := ociPocketSpec(loads.started[0], driver)
	if err := validatePocketSpec(application); err != nil {
		t.Fatalf("generated OCI surface application is invalid: %v", err)
	}
	if _, err := (PocketPlanner{}).Plan(application, []EngineInventory{{
		EngineID: EngineDocker, Available: true, Health: "healthy",
		Capabilities: []string{"image.oci", "health.container"},
	}}); err != nil {
		t.Fatalf("plan generated OCI surface: %v", err)
	}
}

func TestDisplaySurfaceRuntimeOCIWayland(t *testing.T) {
	t.Parallel()

	loads := &fakeDisplayLoads{}
	runtime := NewDisplaySurfaceRuntime(
		NewStore(HostDesktop, displaySurfaceTestCatalog()),
		loads,
	)
	handle, err := runtime.Open(context.Background(), display.SurfaceSpec{
		ID: "wayland-scene", Placement: display.SurfaceOCIWayland,
		Width: 1280, Height: 720,
	})
	if err != nil {
		t.Fatal(err)
	}
	manifest := loads.started[0]
	driver := manifest.Hosts[HostDesktop].Driver
	if driver.Kind != DriverOCI || driver.Build == nil ||
		driver.Build.Context != "." || driver.Build.File != "infra/image/wayland/Containerfile" ||
		len(driver.Endpoints) != 0 || len(driver.Volumes) != 1 {
		t.Fatalf("OCI Wayland driver = %#v", driver)
	}
	volume := driver.Volumes[0]
	if volume.Source != "display-surface-wayland-scene-wayland-runtime" ||
		volume.Target != "/run/xallet-wayland" || volume.Lifecycle != "application" {
		t.Fatalf("Wayland socket volume = %#v", volume)
	}
	if got := handle.Surface.Environment["WAYLAND_DISPLAY"]; got != "wayland-0" {
		t.Fatalf("WAYLAND_DISPLAY = %q", got)
	}
	if got := handle.Surface.Handles["wayland.runtime.volume"]; got != volume.Source {
		t.Fatalf("surface handles = %#v", handle.Surface.Handles)
	}
	if handle.Surface.Backend != display.SurfaceBackendWayland ||
		!containsString(handle.Surface.Capabilities, "display.handle.wayland-socket-volume") {
		t.Fatalf("Wayland surface = %#v", handle.Surface)
	}
	application := ociPocketSpec(manifest, driver)
	if err := validatePocketSpec(application); err != nil {
		t.Fatalf("generated OCI Wayland application is invalid: %v", err)
	}
	if _, err := (PocketPlanner{}).Plan(application, []EngineInventory{{
		EngineID: EngineDocker, Available: true, Health: "healthy",
		Capabilities: []string{"image.oci", "health.container", "volume.lifecycle"},
	}}); err != nil {
		t.Fatalf("plan generated OCI Wayland surface: %v", err)
	}
}

func TestDisplaySurfaceRuntimeVirtualizerAttachesAuthenticatedGateway(t *testing.T) {
	t.Parallel()

	loads := &fakeDisplayLoads{}
	store := NewStore(HostDesktop, displaySurfaceTestCatalog())
	virtualizer := Manifest{
		ID: "desktop-vm", ServiceID: "xallet.display-virtualizer.qemu", Name: "Desktop VM",
		Category: "display-virtualizer",
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{
			Kind: DriverVirtualMachine, Graphics: "vnc",
			Endpoints: map[string]EndpointSpec{"vnc": {Target: 5900, Published: 15900, Protocol: "tcp", Visibility: "private"}},
		}}},
	}
	if _, err := store.RegisterRuntimeManifest(virtualizer); err != nil {
		t.Fatal(err)
	}
	store.SetStatus(virtualizer.ID, StatusRunning, "virtualizer ready")

	runtime := NewDisplaySurfaceRuntime(store, loads)
	handle, err := runtime.Open(context.Background(), display.SurfaceSpec{
		ID: "desktop-view", Placement: display.SurfaceVirtualizer, VirtualizerLoad: virtualizer.ID,
		GatewayPort: 16080, GatewayTokenEnvironment: "DISPLAY_VIEW_TOKEN",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(loads.started) != 1 || loads.started[0].ID != "display-gateway-desktop-view" {
		t.Fatalf("gateway starts = %#v", loads.started)
	}
	gateway := loads.started[0].Hosts[HostDesktop].Driver
	if gateway.Environment["XALLET_DISPLAY_UPSTREAM"] != "host.xallet.internal:15900" ||
		!strings.Contains(strings.Join(gateway.RunArgs, " "), "host.xallet.internal:host-gateway") ||
		gateway.Secrets["XALLET_VNC_GATEWAY_TOKEN"].Environment != "DISPLAY_VIEW_TOKEN" {
		t.Fatalf("gateway driver = %#v", gateway)
	}
	if endpoint := gateway.Endpoints["vnc-websocket"]; endpoint.Published != 16080 || endpoint.Capability != "display.transport.vnc.websocket.authenticated" {
		t.Fatalf("gateway endpoint = %#v", endpoint)
	}
	if handle.Surface.LoadID != virtualizer.ID ||
		handle.Surface.Endpoints[0].URL != "ws://127.0.0.1:16080/v1/vnc" ||
		handle.Surface.Handles["gateway.load"] != "display-gateway-desktop-view" {
		t.Fatalf("virtualizer surface = %#v", handle.Surface)
	}
	if err := handle.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(loads.stopped) != 1 || loads.stopped[0].ID != "display-gateway-desktop-view" {
		t.Fatalf("gateway stops = %#v", loads.stopped)
	}
}

func TestDisplaySurfaceRuntimeVirtualizerRequiresRunningLoad(t *testing.T) {
	t.Parallel()

	store := NewStore(HostDesktop, displaySurfaceTestCatalog())
	if _, err := store.RegisterRuntimeManifest(Manifest{
		ID: "stopped-vm", ServiceID: "xallet.display-virtualizer.qemu",
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{Kind: DriverVirtualMachine, Graphics: "vnc", Endpoints: map[string]EndpointSpec{"vnc": {Target: 5900}}}}},
	}); err != nil {
		t.Fatal(err)
	}
	_, err := NewDisplaySurfaceRuntime(store, &fakeDisplayLoads{}).Open(context.Background(), display.SurfaceSpec{
		ID: "stopped-view", Placement: display.SurfaceVirtualizer, VirtualizerLoad: "stopped-vm",
	})
	if err == nil || !strings.Contains(err.Error(), "must be running") {
		t.Fatalf("open stopped virtualizer surface error = %v", err)
	}
}

func TestDisplaySurfaceAPIControlsNativeSurface(t *testing.T) {
	t.Parallel()

	catalog := NewCatalog(nil)
	store := NewStore(HostDesktop, catalog)
	server := newLegacyInterfaceTestServer(
		HostDesktop,
		catalog,
		store,
		NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{}),
	)
	request := httptest.NewRequest(
		http.MethodPost,
		"/api/display/surfaces",
		bytes.NewBufferString(`{"id":"main-window","placement":"host-native"}`),
	)
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("create native surface status = %d: %s", response.Code, response.Body.String())
	}
	var surface display.Surface
	if err := json.NewDecoder(response.Body).Decode(&surface); err != nil {
		t.Fatal(err)
	}
	if surface.ID != "main-window" || surface.Placement != display.SurfaceHostNative {
		t.Fatalf("surface = %#v", surface)
	}

	request = httptest.NewRequest(
		http.MethodDelete,
		"/api/display/surfaces/main-window",
		nil,
	)
	response = httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusNoContent {
		t.Fatalf("delete native surface status = %d: %s", response.Code, response.Body.String())
	}
}

func TestDisplaySurfaceAPIRequiresControlAuthorization(t *testing.T) {
	t.Parallel()

	catalog := NewCatalog(nil)
	store := NewStore(HostDesktop, catalog)
	server := newLegacyInterfaceTestServer(
		HostDesktop,
		catalog,
		store,
		NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{}),
	)
	if err := server.RequireAdminToken("admin-secret"); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(
		http.MethodPost,
		"/api/display/surfaces",
		bytes.NewBufferString(`{"id":"main-window","placement":"host-native"}`),
	)
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized surface status = %d", response.Code)
	}
}

func TestConnectDisplayEngineToTargetPassesTarget(t *testing.T) {
	t.Parallel()

	var target DisplayInteractionTarget
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request DisplayEngineLaunchRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		target = request.Target
		_ = json.NewEncoder(w).Encode(DisplayEngineInstance{
			APIVersion: DisplayEngineProviderAPIVersion,
			InstanceID: request.InstanceID,
			Adapter:    request.Engine.Adapter,
			Status:     "connected",
			Health: DisplayEngineHealth{
				Status: "connected", ObservedAt: time.Now().UTC(),
			},
		})
	}))
	defer server.Close()
	provider, err := NewDisplayEngineProviderClient(DisplayEngineProviderClientConfig{
		BaseURL: server.URL, Token: "secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = ConnectDisplayEngineToTarget(
		context.Background(),
		provider,
		DisplayInteractionTarget{
			Kind: "browser",
			Endpoints: []DisplayInteractionTargetEndpoint{{
				Name: "cdp", Protocol: "cdp", URL: "http://browser:9222",
			}},
		},
		DisplayEngineLaunchRequest{
			InstanceID: "browser", Engine: DisplayEngineSpec{Adapter: "chromium"},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if endpoint, ok := target.Endpoint("cdp"); !ok || endpoint.URL != "http://browser:9222" {
		t.Fatalf("interaction target = %#v", target)
	}
}
