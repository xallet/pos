package runtime

import (
	"testing"
)

func TestDevContainerManifestResolvesEndToEnd(t *testing.T) {
	// Load the example manifest from the registry.
	catalog, err := NewCatalogFromRegistry("/Users/webong/Workspace/Projects/Akive/xallet")
	if err != nil {
		t.Fatalf("load registry: %v", err)
	}
	manifest, ok := catalog.GetByServiceID("devcontainer-example")
	if !ok {
		t.Fatalf("devcontainer-example manifest not found")
	}
	driver, err := NewSupervisor("/tmp", "desktop", NewStore("desktop", catalog), nil).driverFor(manifest)
	if err != nil {
		t.Fatalf("driverFor: %v", err)
	}
	if driver.Kind != DriverDevContainer {
		t.Fatalf("driver kind = %v, want devcontainer", driver.Kind)
	}
	if driver.DevContainer == nil {
		t.Fatalf("driver.DevContainer is nil")
	}
	spec, err := ResolveDevContainerApplicationSpec(manifest, driver)
	if err != nil {
		t.Fatalf("resolve devcontainer: %v", err)
	}
	svc := spec.Services["main"]
	if svc.Image != "mcr.microsoft.com/devcontainers/javascript-node:20" {
		t.Fatalf("image = %v, want javascript-node:20", svc.Image)
	}
	if !svc.Init {
		t.Fatalf("init = false, want true")
	}
	if svc.User != "node" {
		t.Fatalf("user = %v, want node", svc.User)
	}
	if len(svc.PostStartCommands) == 0 {
		t.Fatalf("post start commands empty")
	}
}
