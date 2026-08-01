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
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := validateApplicationSpec(application); err != nil {
		t.Fatalf("display application is invalid: %v", err)
	}
	if !application.Networks["display"].Internal {
		t.Fatal("display application network is not private")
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
	if provider.DependsOn["surface"].Condition != "service_healthy" {
		t.Fatalf("provider dependency = %#v", provider.DependsOn)
	}
	if provider.Extension.Endpoints["provider"].Visibility != "private" ||
		provider.Extension.Endpoints["cdp"].Visibility != "private" {
		t.Fatalf("provider endpoints are not private: %#v", provider.Extension.Endpoints)
	}
	if provider.Secrets["JANGOLOVA_PROVIDER_TOKEN"].Environment != defaultProviderTokenEnv {
		t.Fatalf("provider secret = %#v", provider.Secrets)
	}
	if len(provider.Volumes) != 1 || provider.Volumes[0].Lifecycle != "retain" {
		t.Fatalf("browser profile is not retained: %#v", provider.Volumes)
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

func TestContainerDisplayEngineSpec(t *testing.T) {
	t.Parallel()

	engine := containerDisplayEngineSpec(DisplayEngineSpec{Adapter: "chromium"})
	var options map[string]any
	if err := json.Unmarshal(engine.Options, &options); err != nil {
		t.Fatal(err)
	}
	if options["address"] != "http://0.0.0.0:9222" ||
		options["profileDir"] != "/data/browser-profile" ||
		options["allowRemoteDebugging"] != true {
		t.Fatalf("container Chromium options = %#v", options)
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
		ID: "browser", ProviderPort: 9222, CDPPort: 9222,
		Engine: DisplayEngineSpec{Adapter: "chromium"},
	})
	if err == nil || !strings.Contains(err.Error(), "ports must be unique") {
		t.Fatalf("port collision error = %v", err)
	}
}
