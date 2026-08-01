package runtime

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/akive/xallet/backend/internal/display"
)

func TestBuildOCIDisplaySessionApplication(t *testing.T) {
	t.Parallel()

	spec := testOCIDisplaySessionSpec(display.SurfaceOCIX11)
	spec.TargetVolumes = []VolumeSpec{{
		Source: "browser-one-data", Target: "/target-data",
		Type: "named", Lifecycle: "retain",
	}}
	application, err := BuildOCIDisplaySessionApplication(
		spec,
		testOCIProviderManifest(),
		testOCITargetManifest(),
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateApplicationSpec(application); err != nil {
		t.Fatalf("display application is invalid: %v", err)
	}
	if !application.Networks["display"].Internal || application.Networks["ingress"].Internal {
		t.Fatalf("display application networks = %#v", application.Networks)
	}
	if len(application.Services) != 4 {
		t.Fatalf("X11 session services = %#v", application.Services)
	}
	surface := application.Services["surface"]
	target := application.Services["target"]
	provider := application.Services["engine-provider"]
	gateway := application.Services["vnc-gateway"]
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
	for name, service := range application.Services {
		if service.Extension.Engine.Pin != EngineDocker {
			t.Fatalf("service %s is not pinned to Docker: %#v", name, service.Extension.Engine)
		}
	}
	plan, err := (ApplicationPlanner{}).Plan(application, []EngineInventory{{
		EngineID: EngineDocker, Available: true,
		Capabilities: []string{
			"health.container", "image.oci", "network.user", "secret.env", "volume.named",
		},
	}})
	if err != nil {
		t.Fatalf("plan private display application: %v", err)
	}
	if len(plan.Services) != 4 {
		t.Fatalf("planned display services = %#v", plan.Services)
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
	if len(application.Services["engine-provider"].Extension.Endpoints) != 1 {
		t.Fatalf("Xallet invented provider endpoints: %#v", application.Services["engine-provider"].Extension.Endpoints)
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
	if err := validateApplicationSpec(application); err != nil {
		t.Fatalf("Wayland display application is invalid: %v", err)
	}
	if len(application.Services) != 3 {
		t.Fatalf("Wayland session services = %#v", application.Services)
	}
	if _, exists := application.Services["vnc-gateway"]; exists {
		t.Fatal("Wayland session unexpectedly contains a VNC gateway")
	}
	surface := application.Services["surface"]
	target := application.Services["target"]
	provider := application.Services["engine-provider"]
	if surface.Image != "example/display-wayland:1" ||
		surface.Build == nil || surface.Build.Context != "infra/display/wayland" {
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
	plan, err := (ApplicationPlanner{}).Plan(application, []EngineInventory{{
		EngineID: EngineDocker, Available: true,
		Capabilities: []string{
			"health.container", "image.oci", "network.user", "secret.env",
			"volume.named", "volume.lifecycle",
		},
	}})
	if err != nil {
		t.Fatalf("plan Wayland display application: %v", err)
	}
	if len(plan.Services) != 3 {
		t.Fatalf("planned Wayland services = %#v", plan.Services)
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

func TestOCIDisplaySessionValidatesTargetEndpointAgainstWorkload(t *testing.T) {
	t.Parallel()

	spec := testOCIDisplaySessionSpec(display.SurfaceOCIX11)
	spec.Target.Endpoints[0].URL = "http://target:9333"
	_, err := BuildOCIDisplaySessionApplication(
		spec,
		testOCIProviderManifest(),
		testOCITargetManifest(),
	)
	if err == nil || !strings.Contains(err.Error(), "must match workload target port 9222") {
		t.Fatalf("target endpoint validation error = %v", err)
	}
}

func TestResolveDisplayWorkloadsByCapability(t *testing.T) {
	t.Parallel()
	providerManifest := testOCIProviderManifest()
	targetManifest := testOCITargetManifest()
	catalog := NewCatalog([]Manifest{providerManifest, targetManifest})
	provider, err := resolveDisplayEngineProviderWorkload(catalog, OCIDisplaySessionSpec{})
	if err != nil {
		t.Fatal(err)
	}
	target, err := resolveDisplayTargetWorkload(catalog, OCIDisplaySessionSpec{})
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
		ID: "provider-workload", ServiceID: "example.interaction-provider",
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
		ID: "target-workload", ServiceID: "example.browser-target",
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
