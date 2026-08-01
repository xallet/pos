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

type fakeDisplayWorkloads struct {
	started []Manifest
	stopped []Manifest
}

func (f *fakeDisplayWorkloads) Start(_ context.Context, manifest Manifest) (State, error) {
	f.started = append(f.started, manifest)
	return State{WorkloadID: manifest.ID, Status: StatusRunning}, nil
}

func (f *fakeDisplayWorkloads) Stop(_ context.Context, manifest Manifest) (State, error) {
	f.stopped = append(f.stopped, manifest)
	return State{WorkloadID: manifest.ID, Status: StatusStopped}, nil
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
	if handle.Surface.WorkloadID != "" || len(handle.Surface.Environment) != 0 {
		t.Fatalf("native surface = %#v", handle.Surface)
	}
}

func TestDisplaySurfaceRuntimeHostX11(t *testing.T) {
	t.Parallel()

	workloads := &fakeDisplayWorkloads{}
	runtime := NewDisplaySurfaceRuntime(
		NewStore(HostDesktop, NewCatalog(nil)),
		workloads,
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
	driver := workloads.started[0].Hosts[HostDesktop].Driver
	if driver.Kind != DriverProcess || driver.Command != "sh" ||
		!strings.Contains(strings.Join(driver.Args, " "), "infra/display/x11/host-entrypoint.sh") ||
		driver.Environment["GEOMETRY"] != "1280x720x24" {
		t.Fatalf("host X11 driver = %#v", driver)
	}
	if err := handle.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := handle.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(workloads.stopped) != 1 {
		t.Fatalf("stop calls = %d", len(workloads.stopped))
	}
}

func TestDisplaySurfaceRuntimeOCIX11(t *testing.T) {
	t.Parallel()

	workloads := &fakeDisplayWorkloads{}
	runtime := NewDisplaySurfaceRuntime(
		NewStore(HostDesktop, NewCatalog(nil)),
		workloads,
	)
	handle, err := runtime.Open(context.Background(), display.SurfaceSpec{
		ID: "container-browser", Placement: display.SurfaceOCIX11,
		ConnectHost: "host.docker.internal",
	})
	if err != nil {
		t.Fatal(err)
	}
	driver := workloads.started[0].Hosts[HostDesktop].Driver
	if driver.Kind != DriverOCI || driver.Build == nil ||
		driver.Build.Context != "infra/display/x11" ||
		driver.Endpoints["x11"].Published != 6099 ||
		driver.Endpoints["vnc"].Published != 5999 {
		t.Fatalf("OCI X11 driver = %#v", driver)
	}
	if got := handle.Surface.Environment["DISPLAY"]; got != "host.docker.internal:99" {
		t.Fatalf("DISPLAY = %q", got)
	}
	application := ociApplicationSpec(workloads.started[0], driver)
	if err := validateApplicationSpec(application); err != nil {
		t.Fatalf("generated OCI surface application is invalid: %v", err)
	}
	if _, err := (ApplicationPlanner{}).Plan(application, []EngineInventory{{
		EngineID: EngineDocker, Available: true,
		Capabilities: []string{"image.oci", "health.container"},
	}}); err != nil {
		t.Fatalf("plan generated OCI surface: %v", err)
	}
}

func TestDisplaySurfaceRuntimeOCIWayland(t *testing.T) {
	t.Parallel()

	workloads := &fakeDisplayWorkloads{}
	runtime := NewDisplaySurfaceRuntime(
		NewStore(HostDesktop, NewCatalog(nil)),
		workloads,
	)
	handle, err := runtime.Open(context.Background(), display.SurfaceSpec{
		ID: "wayland-scene", Placement: display.SurfaceOCIWayland,
		Width: 1280, Height: 720,
	})
	if err != nil {
		t.Fatal(err)
	}
	manifest := workloads.started[0]
	driver := manifest.Hosts[HostDesktop].Driver
	if driver.Kind != DriverOCI || driver.Build == nil ||
		driver.Build.Context != "infra/display/wayland" ||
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
	application := ociApplicationSpec(manifest, driver)
	if err := validateApplicationSpec(application); err != nil {
		t.Fatalf("generated OCI Wayland application is invalid: %v", err)
	}
	if _, err := (ApplicationPlanner{}).Plan(application, []EngineInventory{{
		EngineID: EngineDocker, Available: true,
		Capabilities: []string{"image.oci", "health.container", "volume.lifecycle"},
	}}); err != nil {
		t.Fatalf("plan generated OCI Wayland surface: %v", err)
	}
}

func TestDisplaySurfaceAPIControlsNativeSurface(t *testing.T) {
	t.Parallel()

	catalog := NewCatalog(nil)
	store := NewStore(HostDesktop, catalog)
	server := NewServer(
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
	server := NewServer(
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
