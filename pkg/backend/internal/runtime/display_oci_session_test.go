package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xallet/xallet/internal/display"
	networkprotocol "github.com/xallet/xallet/protocol/network"
)

func TestStopOCIDisplaySessionDisconnectsProviderBeforeTarget(t *testing.T) {
	t.Setenv("TEST_PROVIDER_TOKEN", "provider-secret")
	operations := []string{}
	var operationsMu sync.Mutex
	recordOperation := func(value string) {
		operationsMu.Lock()
		defer operationsMu.Unlock()
		operations = append(operations, value)
	}
	providerClient := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodDelete || r.URL.Path != "/v1/instances/session-browser-one" {
			return testHTTPResponse(http.StatusBadRequest, `{"message":"unexpected request"}`), nil
		}
		if r.Header.Get("Authorization") != "Bearer provider-secret" {
			return testHTTPResponse(http.StatusUnauthorized, `{"message":"unauthorized"}`), nil
		}
		recordOperation("provider disconnect")
		return testHTTPResponse(http.StatusNoContent, ""), nil
	})}

	store := NewStore(HostDesktop, NewCatalog(nil))
	spec := testOCIDisplaySessionSpec(display.SurfaceOCIX11)
	application, err := BuildOCIDisplaySessionApplication(
		spec,
		testOCIProviderManifest(), testOCITargetManifest(),
	)
	if err != nil {
		t.Fatal(err)
	}
	plan := displaySessionTestPlan(application)
	if _, err := store.SavePocket(application, plan); err != nil {
		t.Fatal(err)
	}
	setTestDisplaySessionRuntime(t, store, application, spec, "http://127.0.0.1:17391")
	if _, err := store.SetPocketDesired(application.Name, PocketRunning); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	instances := displaySessionTestInstances(application, now)
	if _, err := store.SetPocketRuntime(application.Name, PocketRunning, instances, ""); err != nil {
		t.Fatal(err)
	}
	engine := &fakeContainerEngine{id: EngineDocker, mu: &operationsMu, ops: &operations}
	supervisor := NewSupervisor(".", HostDesktop, store, nil)
	server := NewServer(HostDesktop, NewCatalog(nil), store, supervisor)
	server.SetContainerEngines(NewContainerEngineRegistry(engine))
	server.displayProviderHTTPClient = providerClient

	if err := server.stopOCIDisplaySession(context.Background(), "browser-one"); err != nil {
		t.Fatal(err)
	}
	disconnectIndex, targetStopIndex := -1, -1
	for index, operation := range operations {
		if operation == "provider disconnect" {
			disconnectIndex = index
		}
		if strings.Contains(operation, "stop xallet-display-session-browser-one-target-1") {
			targetStopIndex = index
		}
	}
	if disconnectIndex < 0 || targetStopIndex < 0 || disconnectIndex >= targetStopIndex {
		t.Fatalf("provider disconnect did not precede target stop: %v", operations)
	}
}

func TestReconcileOCIDisplaySessionReusesRunningInstances(t *testing.T) {
	t.Setenv("TEST_PROVIDER_TOKEN", "provider-secret")
	providerClient := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/instances/session-browser-one" {
			return testHTTPResponse(http.StatusBadRequest, `{"message":"unexpected request"}`), nil
		}
		payload, _ := json.Marshal(DisplayEngineInstance{
			APIVersion: DisplayEngineProviderAPIVersion, InstanceID: "session-browser-one",
			Adapter: "playwright", Status: "connected",
			Health: DisplayEngineHealth{Status: "connected", ObservedAt: time.Now().UTC()},
		})
		return testHTTPResponse(http.StatusOK, string(payload)), nil
	})}

	statePath := filepath.Join(t.TempDir(), ".xallet", "state.json")
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), statePath)
	if err != nil {
		t.Fatal(err)
	}
	spec := testOCIDisplaySessionSpec(display.SurfaceOCIX11)
	spec.Surface.Width = 0
	spec.Surface.Height = 0
	spec.Surface.Monitors = []display.Monitor{
		{ID: "left", Width: 1280, Height: 720, Scale: 1, Transform: "normal", Primary: true},
		{ID: "right", X: 1280, Width: 1280, Height: 720, Scale: 1, Transform: "normal"},
	}
	spec.Surface.Audio = display.AudioRequest{
		Playback: true, SystemCapture: true,
		Grants: display.AudioGrantReferences{Playback: "grant-play", SystemCapture: "grant-monitor"},
	}
	application, err := BuildOCIDisplaySessionApplication(
		spec,
		testOCIProviderManifest(), testOCITargetManifest(),
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SavePocket(application, displaySessionTestPlan(application)); err != nil {
		t.Fatal(err)
	}
	setTestDisplaySessionRuntime(t, store, application, spec, "http://127.0.0.1:17391")
	if _, err := store.SetPocketDesired(application.Name, PocketRunning); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetPocketRuntime(application.Name, PocketRunning, displaySessionTestInstances(application, time.Now().UTC()), ""); err != nil {
		t.Fatal(err)
	}
	if control := store.ControlPlane(); control != nil {
		_ = control.Close()
	}
	restoredStore, err := NewPersistentStore(HostDesktop, NewCatalog(nil), statePath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if control := restoredStore.ControlPlane(); control != nil {
			_ = control.Close()
		}
	}()
	restored, err := restoredStore.GetPocketRuntime(application.Name)
	if err != nil || restored.DisplaySession == nil {
		t.Fatalf("display recovery metadata was not reloaded: record=%+v err=%v", restored, err)
	}
	if len(restored.DisplaySession.Spec.Surface.Monitors) != 2 {
		t.Fatalf("multi-monitor recovery metadata was not preserved: %+v", restored.DisplaySession.Spec.Surface)
	}
	if !restored.DisplaySession.Spec.Surface.Audio.Playback || !restored.DisplaySession.Spec.Surface.Audio.SystemCapture {
		t.Fatalf("audio recovery metadata was not preserved: %+v", restored.DisplaySession.Spec.Surface.Audio)
	}
	operations := &[]string{}
	inspect := map[string]EngineInstanceState{}
	for _, instance := range displaySessionTestInstances(application, time.Now().UTC()) {
		inspect[instance.EngineNativeID] = EngineInstanceState{Exists: true, Running: true, Healthy: true, Health: "healthy", Status: "running"}
	}
	engine := &fakeContainerEngine{id: EngineDocker, mu: &sync.Mutex{}, ops: operations, inspect: inspect}
	supervisor := NewSupervisor(".", HostDesktop, restoredStore, nil)
	server := NewServer(HostDesktop, NewCatalog(nil), restoredStore, supervisor)
	server.SetContainerEngines(NewContainerEngineRegistry(engine))
	server.displayProviderHTTPClient = providerClient

	if failures := server.ReconcileOCIDisplaySessions(context.Background()); len(failures) != 0 {
		t.Fatalf("reconcile failures: %v", failures)
	}
	joined := strings.Join(*operations, "\n")
	if strings.Contains(joined, " create ") || strings.Contains(joined, " start ") || strings.Contains(joined, " stop ") {
		t.Fatalf("recovery duplicated or restarted instances:\n%s", joined)
	}
	if count := strings.Count(joined, "inspect "); count != len(application.Items) {
		t.Fatalf("expected one inspection per existing service, got %d:\n%s", count, joined)
	}
}

func TestReconcileOCIDisplaySessionReconnectsUnhealthyProvider(t *testing.T) {
	t.Setenv("TEST_PROVIDER_TOKEN", "provider-secret")
	methods := []string{}
	providerClient := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		methods = append(methods, r.Method)
		switch r.Method {
		case http.MethodGet:
			payload, _ := json.Marshal(DisplayEngineInstance{
				APIVersion: DisplayEngineProviderAPIVersion, InstanceID: "session-browser-one",
				Adapter: "playwright", Status: "disconnected",
				Health: DisplayEngineHealth{Status: "unhealthy", Message: "target connection lost", ObservedAt: time.Now().UTC()},
			})
			return testHTTPResponse(http.StatusOK, string(payload)), nil
		case http.MethodDelete:
			return testHTTPResponse(http.StatusNoContent, ""), nil
		case http.MethodPost:
			payload, _ := json.Marshal(DisplayEngineInstance{
				APIVersion: DisplayEngineProviderAPIVersion, InstanceID: "session-browser-one",
				Adapter: "playwright", Status: "connected",
				Health: DisplayEngineHealth{Status: "connected", ObservedAt: time.Now().UTC()},
			})
			return testHTTPResponse(http.StatusCreated, string(payload)), nil
		default:
			return testHTTPResponse(http.StatusMethodNotAllowed, `{"message":"unexpected method"}`), nil
		}
	})}
	store := NewStore(HostDesktop, NewCatalog(nil))
	spec := testOCIDisplaySessionSpec(display.SurfaceOCIX11)
	application, err := BuildOCIDisplaySessionApplication(
		spec,
		testOCIProviderManifest(), testOCITargetManifest(),
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SavePocket(application, displaySessionTestPlan(application)); err != nil {
		t.Fatal(err)
	}
	setTestDisplaySessionRuntime(t, store, application, spec, "http://127.0.0.1:17391")
	if _, err := store.SetPocketDesired(application.Name, PocketRunning); err != nil {
		t.Fatal(err)
	}
	instances := displaySessionTestInstances(application, time.Now().UTC())
	if _, err := store.SetPocketRuntime(application.Name, PocketRunning, instances, ""); err != nil {
		t.Fatal(err)
	}
	inspect := map[string]EngineInstanceState{}
	for _, instance := range instances {
		inspect[instance.EngineNativeID] = EngineInstanceState{Exists: true, Running: true, Healthy: true, Health: "healthy", Status: "running"}
	}
	operations := &[]string{}
	engine := &fakeContainerEngine{id: EngineDocker, mu: &sync.Mutex{}, ops: operations, inspect: inspect}
	supervisor := NewSupervisor(".", HostDesktop, store, nil)
	server := NewServer(HostDesktop, NewCatalog(nil), store, supervisor)
	server.SetContainerEngines(NewContainerEngineRegistry(engine))
	server.displayProviderHTTPClient = providerClient
	server.displayProviderWait = func(context.Context, string) error { return nil }

	if failures := server.ReconcileOCIDisplaySessions(context.Background()); len(failures) != 0 {
		t.Fatalf("reconcile failures: %v", failures)
	}
	if got := strings.Join(methods, " "); got != "GET DELETE POST" {
		t.Fatalf("unexpected provider recovery sequence: %s", got)
	}
	if joined := strings.Join(*operations, "\n"); strings.Contains(joined, " stop ") || strings.Contains(joined, " create ") {
		t.Fatalf("provider reconnection restarted healthy Xallet-owned services:\n%s", joined)
	}
}

func TestDisplayProviderReadinessUsesSelectedNetworkOrganizer(t *testing.T) {
	plugin := &recordingNetworkPackage{}
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	supervisor.SetPlugin(&recordingHostBrokerPackage{allowed: true})
	prober := NewDefaultHealthProber(&healthRunner{})
	prober.SetNetworkProbeAdapter(newPackageNetworkProbe(plugin, networkObserverPackageID, "node:main", supervisor))
	prober.SetNetworkFallback(false)
	supervisor.healthProber = prober
	server := NewServer(HostDesktop, NewCatalog(nil), store, supervisor)

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	load := displayProviderReadinessLoad("display.browser-one", "example.interaction-provider")
	if err := server.waitForDisplayProvider(ctx, "http://127.0.0.1:17391", load); err != nil {
		t.Fatal(err)
	}
	var request networkprotocol.Request
	if err := json.Unmarshal(plugin.invocation.Intent, &request); err != nil {
		t.Fatal(err)
	}
	if request.Operation != networkprotocol.OperationProbeTCP || request.Address != "127.0.0.1:17391" {
		t.Fatalf("display readiness did not use the TCP Package contract: %+v", request)
	}
	if plugin.invocation.PocketID != "display.browser-one" || plugin.invocation.ItemID != "engine-provider" ||
		plugin.invocation.Load.ServiceID != "example.interaction-provider" {
		t.Fatalf("display readiness lost scoped identities: %+v", plugin.invocation)
	}
	if len(plugin.invocation.HostDecisions) != 1 || plugin.invocation.HostDecisions[0].Permit == nil {
		t.Fatalf("display readiness did not receive an exact Host permit: %+v", plugin.invocation.HostDecisions)
	}
}

func TestDisplayProviderReadinessFailsClosedWithoutNetworkOrganizer(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	prober := NewDefaultHealthProber(&healthRunner{})
	prober.SetNetworkFallback(false)
	supervisor.healthProber = prober
	server := NewServer(HostDesktop, NewCatalog(nil), store, supervisor)

	started := time.Now()
	err := server.waitForDisplayProvider(context.Background(), "http://127.0.0.1:17391", displayProviderReadinessLoad("display.browser-one", "provider"))
	if err == nil || !strings.Contains(err.Error(), networkHealthUnavailableMessage) {
		t.Fatalf("missing Network Organizer did not fail closed: %v", err)
	}
	if time.Since(started) > time.Second {
		t.Fatal("missing Network Organizer waited instead of failing immediately")
	}
}

func testHTTPResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status, Status: http.StatusText(status),
		Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)),
	}
}

func setTestDisplaySessionRuntime(t *testing.T, store *Store, application PocketSpec, spec OCIDisplaySessionSpec, providerBaseURL string) {
	t.Helper()
	if _, err := store.SetPocketDisplaySession(application.Name, OCIDisplaySessionRuntime{
		Spec:                     spec,
		ProviderLoad:             "example.interaction-provider",
		TargetLoad:               "example.browser-target",
		ProviderBaseURL:          providerBaseURL,
		ProviderTokenEnvironment: "TEST_PROVIDER_TOKEN",
		InteractionInstanceID:    "session-browser-one",
	}); err != nil {
		t.Fatal(err)
	}
}

func displaySessionTestPlan(application PocketSpec) PocketPlan {
	services := make([]PlannedItem, 0, len(application.Items))
	for _, serviceID := range sortedItemIDs(application.Items) {
		services = append(services, PlannedItem{ItemID: serviceID, EngineID: EngineDocker})
	}
	return PocketPlan{PocketID: application.Name, Name: application.Name, Items: services}
}

func displaySessionTestInstances(application PocketSpec, now time.Time) []Load {
	order, _ := pocketItemOrder(application)
	instances := make([]Load, 0, len(order))
	for _, serviceID := range order {
		instances = append(instances, Load{
			ID: application.Name + "." + serviceID + ".1", ServiceID: serviceID, Replica: 1,
			EngineID: EngineDocker, EngineNativeID: engineInstanceName(application.Name, serviceID, 1),
			Status: LoadRunning, Healthy: true, Health: "healthy", ObservedAt: now,
			CreatedAt: now, UpdatedAt: now,
		})
	}
	return instances
}

func TestBuildOCIDisplaySessionPocket(t *testing.T) {
	t.Parallel()

	spec := testOCIDisplaySessionSpec(display.SurfaceOCIX11)
	spec.TargetVolumes = []VolumeSpec{{
		Source: "browser-one-data", Target: "/target-data",
		Type: "named", Lifecycle: "retain",
	}}
	pocket, err := BuildOCIDisplaySessionPocket(spec, testDisplaySessionCatalog(testOCIProviderManifest(), testOCITargetManifest()))
	if err != nil {
		t.Fatal(err)
	}
	if err := validatePocketSpec(pocket); err != nil {
		t.Fatalf("display Pocket is invalid: %v", err)
	}
	if pocket.Extension.Domain != "display-session-browser-one.xt" || pocket.Extension.Mode != "strict" || pocket.Extension.Placement.Strategy != "prefer-local" {
		t.Fatalf("display Pocket composition = %#v", pocket.Extension)
	}
	if !pocket.Networks["display"].Internal || pocket.Networks["ingress"].Internal {
		t.Fatalf("display Pocket networks = %#v", pocket.Networks)
	}
	if len(pocket.Items) != 4 {
		t.Fatalf("X11 session container Items = %#v", pocket.Items)
	}
	surface := pocket.Items["surface"]
	target := pocket.Items["target"]
	provider := pocket.Items["engine-provider"]
	gateway := pocket.Items["vnc-gateway"]
	if surface.Source != "xallet.display-surface.x11.oci" ||
		gateway.Source != "xallet.display-vnc-gateway.oci" {
		t.Fatalf("display helper services were not selected from the registry: surface=%q gateway=%q", surface.Source, gateway.Source)
	}
	for id, item := range pocket.Items {
		if item.ID != id || item.Kind != PocketItemContainer || item.Materialization != PocketItemMaterializesLoad || item.Source == "" {
			t.Fatalf("display item %s is not a named service-backed container Item: %#v", id, item)
		}
	}
	if surface.Extension.Endpoints["vnc"].Published != 0 ||
		surface.Extension.Endpoints["vnc"].Visibility != "application" {
		t.Fatalf("raw VNC endpoint is exposed: %#v", surface.Extension.Endpoints["vnc"])
	}
	if target.Environment["DISPLAY"] != "surface:99" {
		t.Fatalf("target environment = %#v", target.Environment)
	}
	if _, exists := provider.Environment["DISPLAY"]; exists {
		t.Fatalf("interaction provider received target display environment: %#v", provider.Environment)
	}
	if len(target.Volumes) != 1 || target.Volumes[0].Target != "/target-data" {
		t.Fatalf("target volumes = %#v", target.Volumes)
	}
	if provider.DependsOn["target"].Condition != "service_healthy" ||
		target.DependsOn["surface"].Condition != "service_healthy" {
		t.Fatalf("session dependencies: target=%#v provider=%#v", target.DependsOn, provider.DependsOn)
	}
	if provider.Extension.Endpoints["provider-api"].Visibility != "private" ||
		len(provider.Extension.Endpoints) != 1 {
		t.Fatalf("provider endpoints = %#v", provider.Extension.Endpoints)
	}
	if target.Extension.Endpoints["cdp"].Published != 0 ||
		target.Extension.Endpoints["cdp"].Visibility != "application" {
		t.Fatalf("target endpoints = %#v", target.Extension.Endpoints)
	}
	if gateway.Environment["XALLET_VNC_UPSTREAM"] != "surface:5999" ||
		gateway.Extension.Endpoints["vnc-websocket"].Published != 6080 {
		t.Fatalf("authenticated VNC gateway = %#v", gateway)
	}
	for name, service := range pocket.Items {
		if service.Extension.Engine.Pin != EngineDocker {
			t.Fatalf("service %s is not pinned to Docker: %#v", name, service.Extension.Engine)
		}
	}
	plan, err := (PocketPlanner{}).Plan(pocket, []EngineInventory{{
		EngineID: EngineDocker, Available: true, Health: "healthy",
		Capabilities: []string{
			"health.container", "image.oci", "network.user", "secret.env", "volume.named",
		},
	}})
	if err != nil {
		t.Fatalf("plan private display Pocket: %v", err)
	}
	if len(plan.Items) != 4 {
		t.Fatalf("planned display services = %#v", plan.Items)
	}
}

func TestOCIDisplaySessionPreservesOpaqueInteractionOptions(t *testing.T) {
	t.Parallel()

	options := json.RawMessage(`{"engineOwned":true,"port":7447}`)
	spec := testOCIDisplaySessionSpec(display.SurfaceOCIX11)
	spec.Engine = DisplayEngineSpec{Adapter: "custom", Options: options}
	application, err := BuildOCIDisplaySessionApplication(
		spec,
		testOCIProviderManifest(),
		testOCITargetManifest(),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(application.Items["engine-provider"].Extension.Endpoints) != 1 {
		t.Fatalf("Xallet invented provider endpoints: %#v", application.Items["engine-provider"].Extension.Endpoints)
	}
	if string(options) != `{"engineOwned":true,"port":7447}` {
		t.Fatalf("interaction options changed = %s", options)
	}
}

func TestBuildOCIWaylandDisplaySessionApplication(t *testing.T) {
	t.Parallel()

	spec := testOCIDisplaySessionSpec(display.SurfaceOCIWayland)
	spec.Surface.Width = 1280
	spec.Surface.Height = 720
	spec.Surface.OCIImage = "example/display-wayland:1"
	application, err := BuildOCIDisplaySessionApplication(
		spec,
		testOCIProviderManifest(),
		testOCITargetManifest(),
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := validatePocketSpec(application); err != nil {
		t.Fatalf("Wayland display application is invalid: %v", err)
	}
	if len(application.Items) != 3 {
		t.Fatalf("Wayland session services = %#v", application.Items)
	}
	if _, exists := application.Items["vnc-gateway"]; exists {
		t.Fatal("Wayland session unexpectedly contains a VNC gateway")
	}
	surface := application.Items["surface"]
	target := application.Items["target"]
	provider := application.Items["engine-provider"]
	if surface.Image != "example/display-wayland:1" ||
		surface.Build == nil || surface.Build.Context != "." || surface.Build.File != "infra/image/wayland/Containerfile" {
		t.Fatalf("Wayland surface image = %#v", surface)
	}
	if len(surface.Volumes) != 1 {
		t.Fatalf("Wayland surface volumes = %#v", surface.Volumes)
	}
	runtimeVolume := surface.Volumes[0]
	if target.Environment["WAYLAND_DISPLAY"] != "wayland-0" ||
		target.Environment["XDG_RUNTIME_DIR"] != "/run/xallet-wayland" {
		t.Fatalf("Wayland target environment = %#v", target.Environment)
	}
	if len(target.Volumes) != 1 || target.Volumes[0] != runtimeVolume {
		t.Fatalf("Wayland target volume attachment = %#v", target.Volumes)
	}
	if len(provider.Volumes) != 0 || provider.Environment["WAYLAND_DISPLAY"] != "" {
		t.Fatalf("provider unexpectedly owns Wayland attachment: %#v", provider)
	}
	plan, err := (PocketPlanner{}).Plan(application, []EngineInventory{{
		EngineID: EngineDocker, Available: true, Health: "healthy",
		Capabilities: []string{
			"health.container", "image.oci", "network.user", "secret.env",
			"volume.named", "volume.lifecycle",
		},
	}})
	if err != nil {
		t.Fatalf("plan Wayland display application: %v", err)
	}
	if len(plan.Items) != 3 {
		t.Fatalf("planned Wayland services = %#v", plan.Items)
	}
}

func TestBuildOCIMultiMonitorDisplaySessions(t *testing.T) {
	t.Parallel()

	for _, placement := range []display.SurfacePlacement{display.SurfaceOCIX11, display.SurfaceOCIWayland} {
		t.Run(string(placement), func(t *testing.T) {
			spec := testOCIDisplaySessionSpec(placement)
			spec.Surface.Width = 0
			spec.Surface.Height = 0
			spec.Surface.Monitors = []display.Monitor{
				{ID: "left", Width: 1280, Height: 720, Scale: 1, Transform: "normal", Primary: true},
				{ID: "right", X: 1280, Width: 1280, Height: 720, Scale: 1, Transform: "normal"},
			}
			application, err := BuildOCIDisplaySessionApplication(spec, testOCIProviderManifest(), testOCITargetManifest())
			if err != nil {
				t.Fatal(err)
			}
			surface := application.Items["surface"]
			wantLayout := "left,0,0,1280,720,1,normal,true\nright,1280,0,1280,720,1,normal,false"
			if surface.Environment["MONITOR_LAYOUT"] != wantLayout {
				t.Fatalf("monitor layout environment = %q", surface.Environment["MONITOR_LAYOUT"])
			}
			result := testOCIDisplaySessionSurface(t, spec.withDefaults())
			if !containsString(result.Capabilities, "display.surface.multi-monitor") ||
				len(result.RequestedMonitors) != 2 || len(result.Monitors) != 2 {
				t.Fatalf("multi-monitor surface result = %#v", result)
			}
		})
	}
}

func TestBuildOCIRequiredGPUDisplaySession(t *testing.T) {
	t.Parallel()

	spec := testOCIDisplaySessionSpec(display.SurfaceOCIX11)
	spec.Surface.Acceleration.Policy = display.AccelerationRequired
	application, err := BuildOCIDisplaySessionApplication(spec, testOCIProviderManifest(), testOCITargetManifest())
	if err != nil {
		t.Fatal(err)
	}
	target := application.Items["target"]
	if !slices.Contains(target.Extension.Engine.Require, "device.gpu") || len(target.Resources.GPUs) != 1 || target.Resources.GPUs[0] != "all" {
		t.Fatalf("required GPU target delegation = %#v", target)
	}
	planner := PocketPlanner{}
	baseCapabilities := []string{"health.container", "image.oci", "network.user"}
	if _, err := planner.Plan(application, []EngineInventory{{
		EngineID: EngineDocker, Available: true, Health: "healthy", Capabilities: baseCapabilities,
	}}); err == nil || !strings.Contains(err.Error(), "device.gpu") {
		t.Fatalf("required GPU planning error = %v", err)
	}
	if _, err := planner.Plan(application, []EngineInventory{{
		EngineID: EngineDocker, Available: true, Health: "healthy", Capabilities: append(baseCapabilities, "device.gpu"),
	}}); err != nil {
		t.Fatalf("plan required GPU session: %v", err)
	}
}

func TestParseDisplayAcceleration(t *testing.T) {
	t.Parallel()

	software := parseDisplayAcceleration(map[string]string{
		"opengl": "OpenGL vendor string: Mesa\nOpenGL renderer string: llvmpipe (LLVM 15.0)",
	})
	if software.Mode != "software" || software.Renderer == "" || !slices.Contains(software.APIs, "opengl") {
		t.Fatalf("software acceleration observation = %#v", software)
	}
	gpu := parseDisplayAcceleration(map[string]string{
		"egl":    "EGL vendor string: NVIDIA\nOpenGL core profile renderer: NVIDIA RTX 4090",
		"vulkan": "deviceName: NVIDIA RTX 4090",
	})
	if gpu.Mode != "gpu" || gpu.Renderer == "" || len(gpu.APIs) != 2 {
		t.Fatalf("GPU acceleration observation = %#v", gpu)
	}
}

func TestBuildOCIDisplaySessionWithPrivateAudio(t *testing.T) {
	t.Parallel()

	spec := testOCIDisplaySessionSpec(display.SurfaceOCIWayland)
	spec.Surface.Audio = display.AudioRequest{
		Playback: true, Microphone: true, SystemCapture: true,
		Grants: display.AudioGrantReferences{
			Playback: "grant-play", Microphone: "grant-mic", SystemCapture: "grant-monitor",
		},
	}
	application, err := BuildOCIDisplaySessionApplication(spec, testOCIProviderManifest(), testOCITargetManifest())
	if err != nil {
		t.Fatal(err)
	}
	audio, ok := application.Items["audio"]
	if !ok || audio.Image != "xallet/display-audio-pulse:local" || len(audio.Volumes) != 1 ||
		audio.Volumes[0].Lifecycle != "application" {
		t.Fatalf("private audio service = %#v", audio)
	}
	target := application.Items["target"]
	if target.Environment["PULSE_SERVER"] != "unix:"+displayAudioPulseSocket ||
		target.DependsOn["audio"].Condition != "service_healthy" || len(target.Volumes) != 2 {
		t.Fatalf("audio target attachment = %#v", target)
	}
	provider := application.Items["engine-provider"]
	if provider.Environment["PULSE_SERVER"] != "" || len(provider.Volumes) != 0 {
		t.Fatalf("interaction provider received raw audio access: %#v", provider)
	}
	surface := testOCIDisplaySessionSurface(t, spec.withDefaults())
	if !surface.RequestedAudio.Enabled() || !containsString(surface.Capabilities, "display.audio.private") {
		t.Fatalf("audio surface contract = %#v", surface)
	}
}

func TestParsePulseAudioDevices(t *testing.T) {
	t.Parallel()

	request := display.AudioRequest{Playback: true, Microphone: true, SystemCapture: true}
	observation := parsePulseAudioDevices(
		"0\txallet_output\tmodule-null-sink.c\ts16le 2ch 48000Hz\tIDLE\n",
		"1\txallet_output.monitor\tmodule-null-sink.c\ts16le 2ch 48000Hz\tIDLE\n2\txallet_microphone\tmodule-null-source.c\ts16le 2ch 48000Hz\tIDLE\n",
		request,
	)
	if !observation.Ready || !observation.Playback || !observation.Microphone || !observation.SystemCapture || len(observation.Devices) != 3 {
		t.Fatalf("audio observation = %#v", observation)
	}
	missing := parsePulseAudioDevices("", "", request)
	if missing.Ready || !strings.Contains(missing.Reason, "playback") {
		t.Fatalf("missing audio observation = %#v", missing)
	}
}

func TestDisplayAudioRequiresMatchingAutomaticGrants(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), ".xallet", "state.json")
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), statePath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-audio", DisplayName: "Audio"}); err != nil {
		t.Fatal(err)
	}
	account, err := control.UpsertAccount(AccountLinkInput{
		AdapterID: "display", Provider: "xallet", ProviderAccountID: "display-runtime", Status: AccountActive,
	})
	if err != nil {
		t.Fatal(err)
	}
	grant, err := control.UpsertGrant(GrantInput{
		Name: "Playback", AccountLinkID: account.ID,
		EventTypes: []string{display.AudioGrantPlayback}, AllowedFields: []string{"audio"}, Approval: ApprovalAutomatic,
	})
	if err != nil {
		t.Fatal(err)
	}
	spec := testOCIDisplaySessionSpec(display.SurfaceOCIX11)
	spec.Surface.Audio = display.AudioRequest{
		Playback: true, Grants: display.AudioGrantReferences{Playback: grant.ID},
	}
	server := &Server{store: store}
	if err := server.authorizeDisplayAudio(spec.withDefaults()); err != nil {
		t.Fatalf("authorize playback: %v", err)
	}
	spec.Surface.Audio.Grants.Playback = "missing"
	if err := server.authorizeDisplayAudio(spec.withDefaults()); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("missing grant authorization error = %v", err)
	}
	audit, err := control.ListAudit()
	if err != nil || !slices.ContainsFunc(audit, func(entry AuditEntry) bool { return entry.Kind == "DISPLAY_AUDIO_AUTHORIZED" }) {
		t.Fatalf("audio authorization audit = %#v, %v", audit, err)
	}
}

func TestParseEffectiveDisplayMonitorLayouts(t *testing.T) {
	t.Parallel()

	requested := []display.Monitor{
		{ID: "left", Width: 1280, Height: 720, Scale: 1, Transform: "normal", Primary: true},
		{ID: "right", X: 1280, Width: 1280, Height: 720, Scale: 1, Transform: "normal"},
	}
	x11, err := parseX11MonitorLayout(`Monitors: 2
 0: left 1280/338x720/190+0+0 screen
 1: right 1280/338x720/190+1280+0`, requested)
	if err != nil || len(x11) != 2 || x11[1].X != 1280 {
		t.Fatalf("X11 effective layout = %#v, %v", x11, err)
	}
	wayland, err := parseWaylandMonitorLayout([]byte(`[
  {"name":"HEADLESS-1","active":true,"rect":{"x":0,"y":0,"width":1280,"height":720},"scale":1,"transform":"normal"},
  {"name":"HEADLESS-2","active":true,"rect":{"x":1280,"y":0,"width":1280,"height":720},"scale":1,"transform":"normal"}
]`), requested)
	if err != nil || len(wayland) != 2 || wayland[0].ID != "left" {
		t.Fatalf("Wayland effective layout = %#v, %v", wayland, err)
	}
	if _, err := parseWaylandMonitorLayout([]byte(`[{"active":true,"rect":{"x":0,"y":0,"width":640,"height":480},"scale":1,"transform":"normal"}]`), requested); err == nil {
		t.Fatal("mismatched Wayland effective layout was accepted")
	}
	if _, err := parseX11MonitorLayout(`Monitors: 2
 0: left 1280/338x720/190+0+0
 1: right 1280/338x720/190+1280+0 screen`, requested); err == nil {
		t.Fatal("mismatched X11 primary monitor was accepted")
	}
}

func TestOCIWaylandDisplaySessionRejectsVNCConfiguration(t *testing.T) {
	t.Parallel()

	spec := testOCIDisplaySessionSpec(display.SurfaceOCIWayland)
	spec.GatewayPort = 6080
	_, err := BuildOCIDisplaySessionApplication(
		spec,
		testOCIProviderManifest(),
		testOCITargetManifest(),
	)
	if err == nil || !strings.Contains(err.Error(), "VNC gateway is unavailable") {
		t.Fatalf("Wayland VNC validation error = %v", err)
	}
}

func TestOCIWaylandDisplaySessionRejectsRuntimeVolumeConflict(t *testing.T) {
	t.Parallel()

	target := testOCITargetManifest()
	target.Hosts[HostDesktop].Driver.Volumes = []VolumeSpec{{
		Source: "target-data", Target: "/run/xallet-wayland", Type: "named",
	}}
	_, err := BuildOCIDisplaySessionApplication(
		testOCIDisplaySessionSpec(display.SurfaceOCIWayland),
		testOCIProviderManifest(),
		target,
	)
	if err == nil || !strings.Contains(err.Error(), "conflicts with the surface runtime") {
		t.Fatalf("Wayland runtime conflict error = %v", err)
	}
}

func TestOCIDisplaySessionRejectsAudioRuntimeVolumeConflict(t *testing.T) {
	t.Parallel()

	spec := testOCIDisplaySessionSpec(display.SurfaceOCIX11)
	spec.Surface.Audio = display.AudioRequest{
		Playback: true, Grants: display.AudioGrantReferences{Playback: "grant-play"},
	}
	target := testOCITargetManifest()
	target.Hosts[HostDesktop].Driver.Volumes = []VolumeSpec{{
		Source: "untrusted-audio", Target: displayAudioRuntimeDirectory, Type: "named",
	}}
	_, err := BuildOCIDisplaySessionApplication(spec, testOCIProviderManifest(), target)
	if err == nil || !strings.Contains(err.Error(), "conflicts with the surface runtime") {
		t.Fatalf("audio runtime conflict error = %v", err)
	}
}

func TestOCIDisplaySessionRequiresOnePinnedContainerEngine(t *testing.T) {
	t.Parallel()

	provider := testOCIProviderManifest()
	provider.Hosts[HostDesktop].Driver.Engine = EnginePlacement{}
	target := testOCITargetManifest()
	target.Hosts[HostDesktop].Driver.Engine = EnginePlacement{}
	_, err := BuildOCIDisplaySessionApplication(
		testOCIDisplaySessionSpec(display.SurfaceOCIX11),
		provider,
		target,
	)
	if err == nil || !strings.Contains(err.Error(), "requires containerEngine") {
		t.Fatalf("unplaced session error = %v", err)
	}
}

func TestOCIWaylandDisplaySessionRequiresTargetCapability(t *testing.T) {
	t.Parallel()

	target := testOCITargetManifest()
	target.Capabilities = []string{
		defaultDisplayTargetCapability,
		displayTargetSurfacePrefix + string(display.SurfaceBackendX11),
	}
	_, err := BuildOCIDisplaySessionApplication(
		testOCIDisplaySessionSpec(display.SurfaceOCIWayland),
		testOCIProviderManifest(),
		target,
	)
	if err == nil || !strings.Contains(err.Error(), "display.surface.consume.wayland") {
		t.Fatalf("Wayland target capability error = %v", err)
	}
}

func TestOCIX11DisplaySessionRequiresTargetCapability(t *testing.T) {
	t.Parallel()

	target := testOCITargetManifest()
	target.Capabilities = []string{defaultDisplayTargetCapability}
	_, err := BuildOCIDisplaySessionApplication(
		testOCIDisplaySessionSpec(display.SurfaceOCIX11),
		testOCIProviderManifest(),
		target,
	)
	if err == nil || !strings.Contains(err.Error(), "display.surface.consume.x11") {
		t.Fatalf("X11 target capability error = %v", err)
	}
}

func TestOCIDisplaySessionRejectsObsoleteEnginePackaging(t *testing.T) {
	t.Parallel()

	spec := testOCIDisplaySessionSpec(display.SurfaceOCIX11)
	spec.EngineEndpoints = map[string]EndpointSpec{
		"cdp": {Target: 9222, Published: 19222, Protocol: "http"},
	}
	_, err := BuildOCIDisplaySessionApplication(
		spec,
		testOCIProviderManifest(),
		testOCITargetManifest(),
	)
	if err == nil || !strings.Contains(err.Error(), "engineEndpoints is obsolete") {
		t.Fatalf("obsolete engine packaging error = %v", err)
	}
}

func TestOCIDisplaySessionValidatesTargetEndpointAgainstLoad(t *testing.T) {
	t.Parallel()

	spec := testOCIDisplaySessionSpec(display.SurfaceOCIX11)
	spec.Target.Endpoints[0].URL = "http://target:9333"
	_, err := BuildOCIDisplaySessionApplication(
		spec,
		testOCIProviderManifest(),
		testOCITargetManifest(),
	)
	if err == nil || !strings.Contains(err.Error(), "must match load target port 9222") {
		t.Fatalf("target endpoint validation error = %v", err)
	}
}

func TestResolveDisplayLoadsByCapability(t *testing.T) {
	t.Parallel()
	providerManifest := testOCIProviderManifest()
	targetManifest := testOCITargetManifest()
	catalog := NewCatalog([]Manifest{providerManifest, targetManifest})
	provider, err := resolveDisplayEngineProviderLoad(catalog, OCIDisplaySessionSpec{})
	if err != nil {
		t.Fatal(err)
	}
	target, err := resolveDisplayTargetLoad(catalog, OCIDisplaySessionSpec{})
	if err != nil {
		t.Fatal(err)
	}
	if provider.Manifest.ServiceID != providerManifest.ServiceID ||
		provider.EndpointName != "provider-api" ||
		provider.CredentialEnvironment != "TEST_PROVIDER_TOKEN" ||
		target.Manifest.ServiceID != targetManifest.ServiceID {
		t.Fatalf("resolved provider=%#v target=%#v", provider, target)
	}
}

func testOCIDisplaySessionSpec(placement display.SurfacePlacement) OCIDisplaySessionSpec {
	return OCIDisplaySessionSpec{
		ID:      "browser-one",
		Surface: display.SurfaceSpec{Placement: placement, DisplayNumber: 99},
		Engine: DisplayEngineSpec{
			Adapter: "playwright",
			Options: json.RawMessage(`{"headless":false}`),
		},
		Target: DisplayInteractionTarget{
			Kind: "browser",
			Endpoints: []DisplayInteractionTargetEndpoint{{
				Name: "cdp", Protocol: "cdp", URL: "http://target:9222",
			}},
		},
	}
}

func testOCIProviderManifest() Manifest {
	return Manifest{
		ID: "provider-load", ServiceID: "example.interaction-provider",
		Name:         "Example interaction provider",
		Capabilities: []string{defaultEngineProviderCapability},
		Hosts: map[HostKind]HostTarget{
			HostDesktop: {
				Enabled: true,
				Driver: &Driver{
					Kind: DriverOCI, Image: "example/interaction-provider:1",
					Build:      &ImageBuildSpec{Context: "providers/example", File: "Containerfile"},
					PullPolicy: "never",
					Args:       []string{"serve", "--bind", "0.0.0.0:17391"},
					Engine:     EnginePlacement{Pin: EngineDocker},
					Endpoints: map[string]EndpointSpec{
						"provider-api": {
							Capability: engineProviderEndpointCapability,
							Target:     17391, Published: 17391,
							Protocol: "http", Visibility: "private",
						},
					},
					Secrets: map[string]SecretReference{
						"PROVIDER_AUTH": {
							Environment: "TEST_PROVIDER_TOKEN", Required: true,
							Purpose: engineProviderBearerPurpose,
						},
					},
					ContainerHealth: &ContainerHealthSpec{
						Command: []string{"provider-health"}, Retries: 3,
					},
				},
			},
		},
	}
}

func testOCITargetManifest() Manifest {
	return Manifest{
		ID: "target-load", ServiceID: "example.browser-target",
		Name: "Example browser target",
		Capabilities: []string{
			defaultDisplayTargetCapability,
			displayTargetSurfacePrefix + string(display.SurfaceBackendX11),
			displayTargetSurfacePrefix + string(display.SurfaceBackendWayland),
		},
		Hosts: map[HostKind]HostTarget{
			HostDesktop: {
				Enabled: true,
				Driver: &Driver{
					Kind: DriverOCI, Image: "example/browser-target:1",
					Build:      &ImageBuildSpec{Context: "targets/example", File: "Containerfile"},
					PullPolicy: "never",
					Args:       []string{"browser", "--remote-debugging-port=9222"},
					Engine:     EnginePlacement{Pin: EngineDocker},
					Endpoints: map[string]EndpointSpec{
						"cdp": {Target: 9222, Protocol: "http", Visibility: "application"},
					},
					ContainerHealth: &ContainerHealthSpec{
						Command: []string{"target-health"}, Retries: 3,
					},
				},
			},
		},
	}
}

// BuildOCIDisplaySessionApplication is a test-only compatibility helper for
// old test fixtures. Production code resolves every display component from a
// registry Catalog through BuildOCIDisplaySessionPocket.
func BuildOCIDisplaySessionApplication(spec OCIDisplaySessionSpec, provider Manifest, targets ...Manifest) (PocketSpec, error) {
	if len(targets) != 1 {
		return PocketSpec{}, fmt.Errorf("display session requires exactly one target manifest")
	}
	return BuildOCIDisplaySessionPocket(spec, testDisplaySessionCatalog(provider, targets[0]))
}

func testOCIDisplaySessionSurface(t *testing.T, spec OCIDisplaySessionSpec) display.Surface {
	t.Helper()
	_, _, services, err := resolveDisplaySessionServices(testDisplaySessionCatalog(testOCIProviderManifest(), testOCITargetManifest()), spec)
	if err != nil {
		t.Fatal(err)
	}
	_, surface, err := buildOCIDisplaySessionSurface(spec, EnginePlacement{}, services.Surface)
	if err != nil {
		t.Fatal(err)
	}
	return surface
}

func testDisplaySessionCatalog(provider, target Manifest) Catalog {
	manifests := []Manifest{provider, target}
	manifests = append(manifests,
		testDisplayOCIService("xallet.display-surface.x11.oci", "OCI X11 Display Surface", []string{"display.surface.oci.x11", "display.surface", "display.surface.x11"}, "xallet/display-x11:local", "infra/image/x11/Containerfile"),
		testDisplayOCIService("xallet.display-surface.wayland.oci", "OCI Wayland Display Surface", []string{"display.surface.oci.wayland", "display.surface", "display.surface.wayland", "display.handle.wayland-socket-volume"}, "xallet/display-wayland:local", "infra/image/wayland/Containerfile"),
		testDisplayOCIService("xallet.display-audio.oci", "OCI Display Audio", []string{"display.audio.private"}, "xallet/display-audio-pulse:local", "infra/image/audio/Containerfile"),
		testDisplayOCIService("xallet.display-vnc-gateway.oci", "OCI Display VNC Gateway", []string{"display.transport.vnc.websocket.authenticated"}, "xallet/vnc-gateway:local", "infra/image/vnc-gateway/Containerfile"),
	)
	return NewCatalog(manifests)
}

func testDisplayOCIService(id, name string, capabilities []string, image, containerfile string) Manifest {
	return Manifest{
		ID: id, ServiceID: id, Name: name, Version: "0.1.0", Category: "display",
		Capabilities: capabilities,
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{
			Kind: DriverOCI, Image: image, Build: &ImageBuildSpec{Context: ".", File: containerfile},
			Engine: EnginePlacement{Pin: EngineDocker},
			Endpoints: map[string]EndpointSpec{
				"vnc-websocket": {Target: 6080, Protocol: "ws", Visibility: "private"},
			},
			Secrets: map[string]SecretReference{"XALLET_VNC_GATEWAY_TOKEN": {Environment: "XALLET_VNC_GATEWAY_TOKEN", Required: true}},
		}}},
	}
}
