package runtime

import (
	"path/filepath"
	"testing"
)

func TestPublishWorkloadEndpointsRegistersLocalHostCapability(t *testing.T) {
	store, err := NewPersistentStore(
		HostDesktop,
		NewCatalog(nil),
		filepath.Join(t.TempDir(), ".xallet", "state.json"),
	)
	if err != nil {
		t.Fatalf("create persistent store: %v", err)
	}
	defer store.ControlPlane().Close()
	if _, err := store.ControlPlane().PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatalf("configure entity: %v", err)
	}
	workload := Manifest{
		ID:        "11111111-1111-4111-8111-111111111111",
		ServiceID: "example-api",
	}
	endpoints := map[string]EndpointSpec{
		"api": {
			Capability: "example.request",
			Target:     8080,
			Published:  18080,
			Protocol:   "http",
			Visibility: "host",
		},
		"raw": {
			Target:     9090,
			Published:  19090,
			Protocol:   "http",
			Visibility: "host",
		},
	}

	published, err := store.PublishWorkloadEndpoints(workload, endpoints, "127.0.0.1", true)
	if err != nil {
		t.Fatalf("publish workload endpoints: %v", err)
	}
	if len(published) != 1 {
		t.Fatalf("expected only the explicitly capable endpoint, got %+v", published)
	}
	if published[0].Capability != "example.request" || published[0].URL != "http://127.0.0.1:18080" || !published[0].Enabled {
		t.Fatalf("unexpected published endpoint: %+v", published[0])
	}
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatalf("load local identity: %v", err)
	}
	node, ok := store.GetNode(identity.NodeID)
	if !ok || node.TrustLevel != NodeTrustTrusted || !containsString(node.Capabilities, "example.request") {
		t.Fatalf("expected trusted local host capability, got %+v", node)
	}

	disabled, err := store.PublishWorkloadEndpoints(workload, endpoints, "127.0.0.1", false)
	if err != nil {
		t.Fatalf("disable workload endpoints: %v", err)
	}
	if len(disabled) != 1 || disabled[0].Enabled {
		t.Fatalf("expected disabled workload endpoint, got %+v", disabled)
	}
}

func TestPublishEntityWorkloadEndpointRequiresAdvertisedHost(t *testing.T) {
	store, err := NewPersistentStore(
		HostDesktop,
		NewCatalog(nil),
		filepath.Join(t.TempDir(), ".xallet", "state.json"),
	)
	if err != nil {
		t.Fatalf("create persistent store: %v", err)
	}
	defer store.ControlPlane().Close()
	if _, err := store.ControlPlane().PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatalf("configure entity: %v", err)
	}
	_, err = store.PublishWorkloadEndpoints(
		Manifest{ID: "22222222-2222-4222-8222-222222222222", ServiceID: "example-api"},
		map[string]EndpointSpec{
			"api": {
				Capability: "example.request",
				Target:     8080,
				Published:  18080,
				Protocol:   "http",
				Visibility: "entity",
			},
		},
		"127.0.0.1",
		true,
	)
	if err == nil {
		t.Fatal("expected entity endpoint publication to reject loopback advertise host")
	}
}
