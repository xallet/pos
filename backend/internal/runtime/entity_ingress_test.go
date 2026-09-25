package runtime

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEntityIngressRoutesOnlyToFreshHealthyLoadEndpoint(t *testing.T) {
	load := Manifest{
		ID: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", ServiceID: "ingress-api",
		Hosts: map[HostKind]HostTarget{
			HostDesktop: {
				Enabled: true,
				Driver:  &Driver{Kind: DriverOCI, Image: "example/ingress:1"},
			},
		},
	}
	catalog := NewCatalog([]Manifest{load})
	store, err := NewPersistentStore(
		HostDesktop, catalog,
		filepath.Join(t.TempDir(), ".xallet", "state.json"),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-1", DisplayName: "Entity"}); err != nil {
		t.Fatal(err)
	}
	identity, _ := store.LocalIdentity()
	_, _ = store.UpsertNode(NodeRecordInput{
		NodeID: identity.NodeID, EntityID: "entity-1",
		NodeKind: NodeKindHost, PeerRole: PeerRoleMain,
		Placement: NodePlacementDevice, Platform: "desktop",
		PublicKey: identity.PublicKey, TrustLevel: NodeTrustTrusted,
	})
	now := time.Now().UTC()
	placement := LoadPlacement{
		LoadID: load.ID, ServiceID: load.ServiceID,
		EntityID: "entity-1", TargetNodeID: identity.NodeID,
		EngineID: EngineDocker, Revision: 1,
		Status: LoadPlacementPlanned, CreatedAt: now, UpdatedAt: now,
	}
	if err := control.applyLoadPlacement(placement); err != nil {
		t.Fatal(err)
	}
	if err := control.applyLoadObservation(LoadObservation{
		LoadID: load.ID, ServiceID: load.ServiceID,
		EntityID: "entity-1", NodeID: identity.NodeID,
		PlacementRevision: 1, DesiredStatus: StatusRunning, Status: StatusRunning,
		Health: HealthState{Status: HealthHealthy}, ObservedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	enabled := true
	if _, err := control.UpsertEndpoint(identity.NodeID, NodeEndpointInput{
		ID:         loadEndpointID(load.ID, "http"),
		Capability: "example.request", URL: "http://127.0.0.1:18080",
		Enabled: &enabled,
	}); err != nil {
		t.Fatal(err)
	}
	ingress, err := control.UpsertEntityIngress(EntityIngressInput{
		Name: "Example API", PathPrefix: "/v1",
		TargetCapability: "example.request", TLS: EntityIngressTLSOptional,
	})
	if err != nil {
		t.Fatal(err)
	}
	var upstreamPath, ingressHeader string
	server := newLegacyInterfaceTestServer(
		HostDesktop, catalog, store,
		NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{}),
	)
	server.ingressTransport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		upstreamPath = request.URL.Path
		ingressHeader = request.Header.Get("X-Xallet-Ingress-ID")
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader("proxied")),
		}, nil
	})
	request := httptest.NewRequest(http.MethodGet, "/ingress/"+ingress.ID+"/users", nil)
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Body.String() != "proxied" {
		t.Fatalf("unexpected ingress response %d: %s", response.Code, response.Body.String())
	}
	if upstreamPath != "/v1/users" || ingressHeader != ingress.ID {
		t.Fatalf("unexpected proxy request path=%s ingress=%s", upstreamPath, ingressHeader)
	}

	required, err := control.UpsertEntityIngress(EntityIngressInput{
		Name: "Secure API", TargetCapability: "example.request",
		TLS: EntityIngressTLSRequired,
	})
	if err != nil {
		t.Fatal(err)
	}
	request = httptest.NewRequest(http.MethodGet, "/ingress/"+required.ID, nil)
	response = httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusUpgradeRequired {
		t.Fatalf("expected TLS enforcement, got %d", response.Code)
	}

	stalePlacement := placement
	stalePlacement.Revision = 2
	stalePlacement.UpdatedAt = now.Add(time.Second)
	if err := control.applyLoadPlacement(stalePlacement); err != nil {
		t.Fatal(err)
	}
	if targets := server.healthyIngressTargets(control, ingress.TargetCapability); len(targets) != 0 {
		t.Fatalf("old placement observation must not remain ingress eligible after failover: %+v", targets)
	}
}
