package runtime

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/akive/xallet/backend/internal/display"
)

func TestBuildOCIDisplaySessionApplication(t *testing.T) {
	t.Parallel()

	application, err := BuildOCIDisplaySessionApplication(OCIDisplaySessionSpec{
		ID: "browser-one",
		Surface: display.SurfaceSpec{
			DisplayNumber: 99,
		},
		Engine: DisplayEngineSpec{
			Adapter: "chromium",
			Source:  "https://example.test",
			Options: json.RawMessage(`{"address":"http://0.0.0.0:9444"}`),
		},
		EngineEndpoints: map[string]EndpointSpec{
			"automation": {
				Capability: "display.engine.automate",
				Target:     9444, Published: 19444, Protocol: "tcp",
			},
		},
		EngineVolumes: []VolumeSpec{{
			Source: "browser-one-data", Target: "/engine-data",
			Type: "named", Lifecycle: "retain",
		}},
	}, testOCIProviderManifest())
	if err != nil {
		t.Fatal(err)
	}
	if err := validateApplicationSpec(application); err != nil {
		t.Fatalf("display application is invalid: %v", err)
	}
	if !application.Networks["display"].Internal {
		t.Fatal("display application network is not private")
	}
	if application.Networks["ingress"].Internal {
		t.Fatal("display ingress network cannot publish loopback endpoints")
	}
	surface := application.Services["surface"]
	provider := application.Services["engine-provider"]
	gateway := application.Services["vnc-gateway"]
	if surface.Extension.Endpoints["vnc"].Published != 0 ||
		surface.Extension.Endpoints["vnc"].Visibility != "application" {
		t.Fatalf("raw VNC endpoint is exposed: %#v", surface.Extension.Endpoints["vnc"])
	}
	if provider.Environment["DISPLAY"] != "surface:99" {
		t.Fatalf("provider environment = %#v", provider.Environment)
	}
	if len(surface.Networks) != 1 || len(provider.Networks) != 2 || len(gateway.Networks) != 2 {
		t.Fatalf("display network isolation is incorrect: surface=%#v provider=%#v gateway=%#v", surface.Networks, provider.Networks, gateway.Networks)
	}
	if provider.Image != "example/engine-provider:1" || provider.Build == nil ||
		provider.Build.Context != "providers/example" {
		t.Fatalf("engine provider build = %#v", provider.Build)
	}
	if provider.PullPolicy != "never" {
		t.Fatalf("engine provider pull policy = %q", provider.PullPolicy)
	}
	if provider.DependsOn["surface"].Condition != "service_healthy" {
		t.Fatalf("provider dependency = %#v", provider.DependsOn)
	}
	if provider.Extension.Endpoints["provider-api"].Visibility != "private" ||
		provider.Extension.Endpoints["automation"].Visibility != "private" ||
		provider.Extension.Endpoints["automation"].Target != 9444 ||
		provider.Extension.Endpoints["automation"].Published != 19444 {
		t.Fatalf("provider endpoints are not private: %#v", provider.Extension.Endpoints)
	}
	if provider.Secrets["PROVIDER_AUTH"].Environment != "TEST_PROVIDER_TOKEN" {
		t.Fatalf("provider secret = %#v", provider.Secrets)
	}
	if len(provider.Volumes) != 1 || provider.Volumes[0].Target != "/engine-data" ||
		provider.Volumes[0].Lifecycle != "retain" {
		t.Fatalf("engine volumes were not preserved: %#v", provider.Volumes)
	}
	if gateway.Environment["XALLET_VNC_UPSTREAM"] != "surface:5999" ||
		gateway.Extension.Endpoints["vnc-websocket"].Published != 6080 ||
		gateway.Extension.Endpoints["vnc-websocket"].Visibility != "private" {
		t.Fatalf("authenticated VNC gateway = %#v", gateway)
	}
	if surface.Extension.Endpoints["vnc"].Published != 0 {
		t.Fatal("raw VNC was published alongside the authenticated gateway")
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
	if len(plan.Services) != 3 {
		t.Fatalf("planned display services = %#v", plan.Services)
	}
}

func TestOCIDisplaySessionPreservesOpaqueEngineOptions(t *testing.T) {
	t.Parallel()

	options := json.RawMessage(`{"engineOwned":true,"port":7447}`)
	application, err := BuildOCIDisplaySessionApplication(OCIDisplaySessionSpec{
		ID:     "opaque-engine",
		Engine: DisplayEngineSpec{Adapter: "custom", Options: options},
	}, testOCIProviderManifest())
	if err != nil {
		t.Fatal(err)
	}
	if len(application.Services["engine-provider"].Extension.Endpoints) != 1 {
		t.Fatalf("Xallet invented engine endpoints: %#v", application.Services["engine-provider"].Extension.Endpoints)
	}
	if string(options) != `{"engineOwned":true,"port":7447}` {
		t.Fatalf("engine options changed = %s", options)
	}
}

func TestResolveDisplayEngineEndpointPorts(t *testing.T) {
	t.Parallel()

	instance := resolveDisplayEngineEndpointPorts(DisplayEngineInstance{
		Endpoints: []DisplayEngineEndpoint{{
			Protocol: "cdp", URL: "http://0.0.0.0:9222", TargetPort: 9222,
		}},
	}, map[int]int{9222: 19222})
	if got := instance.Endpoints[0].URL; got != "http://127.0.0.1:19222" {
		t.Fatalf("resolved endpoint = %q", got)
	}
}

func TestOCIDisplaySessionRejectsPortCollision(t *testing.T) {
	t.Parallel()

	_, err := BuildOCIDisplaySessionApplication(OCIDisplaySessionSpec{
		ID: "browser", ProviderPort: 9222,
		Engine: DisplayEngineSpec{Adapter: "chromium"},
		EngineEndpoints: map[string]EndpointSpec{
			"automation": {Target: 9444, Published: 9222, Protocol: "tcp"},
		},
	}, testOCIProviderManifest())
	if err == nil || !strings.Contains(err.Error(), "conflicts with provider") {
		t.Fatalf("port collision error = %v", err)
	}
}

func TestResolveDisplayEngineProviderWorkloadByCapability(t *testing.T) {
	t.Parallel()
	manifest := testOCIProviderManifest()
	provider, err := resolveDisplayEngineProviderWorkload(
		NewCatalog([]Manifest{manifest}),
		OCIDisplaySessionSpec{},
	)
	if err != nil {
		t.Fatal(err)
	}
	if provider.Manifest.ServiceID != manifest.ServiceID ||
		provider.EndpointName != "provider-api" ||
		provider.CredentialEnvironment != "TEST_PROVIDER_TOKEN" {
		t.Fatalf("resolved provider = %#v", provider)
	}
}

func testOCIProviderManifest() Manifest {
	return Manifest{
		ID: "provider-workload", ServiceID: "example.engine-provider",
		Name:         "Example engine provider",
		Capabilities: []string{defaultEngineProviderCapability},
		Hosts: map[HostKind]HostTarget{
			HostDesktop: {
				Enabled: true,
				Driver: &Driver{
					Kind: DriverOCI, Image: "example/engine-provider:1",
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
