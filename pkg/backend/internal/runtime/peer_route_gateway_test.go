package runtime

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestPeerRouteGatewayRequiresLocalCredentialAndForwardsSignedLease(t *testing.T) {
	storeA, controlA := newRoutingTestStore(t)
	storeB, controlB := newRoutingTestStore(t)
	for _, control := range []*ControlPlane{controlA, controlB} {
		if _, err := control.PutEntity(EntityInput{ID: "entity-peer-route", DisplayName: "Peer Route"}); err != nil {
			t.Fatal(err)
		}
	}
	identityA, _ := storeA.LocalIdentity()
	identityB, _ := storeB.LocalIdentity()
	now := time.Now().UTC()
	nodeA := NodeRecordInput{NodeID: identityA.NodeID, EntityID: "entity-peer-route", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: identityA.PublicKey, TrustLevel: NodeTrustTrusted, LastSeen: now}
	nodeB := NodeRecordInput{NodeID: identityB.NodeID, EntityID: "entity-peer-route", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", PublicKey: identityB.PublicKey, TrustLevel: NodeTrustTrusted, LastSeen: now}
	for _, entry := range []struct {
		store *Store
		nodes []NodeRecordInput
	}{{storeA, []NodeRecordInput{nodeA, nodeB}}, {storeB, []NodeRecordInput{nodeB, nodeA}}} {
		for _, node := range entry.nodes {
			if _, err := entry.store.UpsertNode(node); err != nil {
				t.Fatal(err)
			}
		}
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/status" || r.Header.Get("X-Xallet-Peer-Source") != identityA.NodeID || r.Header.Get("Authorization") != "" {
			t.Fatalf("unexpected peer route upstream request: path=%s source=%q authorization=%q", r.URL.Path, r.Header.Get("X-Xallet-Peer-Source"), r.Header.Get("Authorization"))
		}
		_, _ = w.Write([]byte("peer-routed"))
	}))
	defer upstream.Close()
	upstreamURL, _ := url.Parse(upstream.URL)
	port, _ := strconv.Atoi(upstreamURL.Port())
	lease := RouteLease{ID: "lease-peer-route", EntityID: "entity-peer-route", PocketID: "pocket", RouteKey: "web-api", SourceNodeID: identityA.NodeID, TargetNodeID: identityB.NodeID, Hostname: "api.support.xt", Protocol: "http", Visibility: "entity", GatewayPort: port, Revision: 1, Status: RouteLeaseActive, ExpiresAt: now.Add(time.Minute), CreatedAt: now, UpdatedAt: now}
	for _, control := range []*ControlPlane{controlA, controlB} {
		if err := control.UpsertRouteLease(lease); err != nil {
			t.Fatal(err)
		}
	}
	enabled := true
	if _, err := controlA.UpsertEndpoint(identityB.NodeID, NodeEndpointInput{Capability: peerGatewayCapability, URL: "https://peer-b.example/rpc/xallet.peer.v1/route-leases", Enabled: &enabled}); err != nil {
		t.Fatal(err)
	}
	serverB := NewServer(HostDesktop, NewCatalog(nil), storeB, NewSupervisor(t.TempDir(), HostDesktop, storeB, &fakeRunner{}))
	if err := serverB.RequireAdminToken("operator"); err != nil {
		t.Fatal(err)
	}
	controlA.client = &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		recorder := httptest.NewRecorder()
		serverB.Routes().ServeHTTP(recorder, request)
		return recorder.Result(), nil
	})}
	gateway := NewPeerRouteGateway()
	defer gateway.Close()
	binding, err := gateway.Bind(controlA, lease)
	if err != nil {
		t.Fatal(err)
	}
	bindingURL, err := url.Parse(binding.URL)
	if err != nil {
		t.Fatal(err)
	}
	password, _ := bindingURL.User.Password()
	localURL := "http://127.0.0.1:" + bindingURL.Port() + "/v1/status"
	unauthorized, err := http.Get(localURL)
	if err != nil {
		t.Fatal(err)
	}
	if unauthorized.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated peer route status = %d", unauthorized.StatusCode)
	}
	_ = unauthorized.Body.Close()
	request, _ := http.NewRequest(http.MethodGet, localURL, nil)
	request.SetBasicAuth("xallet", password)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusOK || string(body) != "peer-routed" {
		t.Fatalf("peer route response = %d %q", response.StatusCode, body)
	}
}

func TestPrepareOCIPeerRoutesBlocksUntilDistributedRouteIsActive(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-prepare-route", DisplayName: "Prepare route"}); err != nil {
		t.Fatal(err)
	}
	identity, _ := store.LocalIdentity()
	now := time.Now().UTC()
	remoteKey := newTestNodeKey(t)
	for _, node := range []NodeRecordInput{
		{NodeID: identity.NodeID, EntityID: "entity-prepare-route", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: identity.PublicKey, TrustLevel: NodeTrustTrusted, LastSeen: now},
		{NodeID: "remote-api", EntityID: "entity-prepare-route", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", PublicKey: remoteKey.publicKey, TrustLevel: NodeTrustTrusted, LastSeen: now},
	} {
		if _, err := store.UpsertNode(node); err != nil {
			t.Fatal(err)
		}
	}
	pocket, err := store.UpsertPocket(PocketInput{
		ID:          "57575757-5757-4575-8575-575757575757",
		Composition: &PocketComposition{Domain: "prepare.xt", Placement: PocketPlacement{Strategy: "distributed"}},
		Items: []PocketItemInput{
			{ID: "web", Kind: PocketItemContainer, Image: "example/web:1", Connects: []PocketItemConnection{{Item: "api", Endpoint: "http"}}},
			{ID: "api", Kind: PocketItemContainer, Image: "example/api:1", Endpoints: map[string]EndpointSpec{"http": {Target: 8080, Published: 18081, Protocol: "http", Visibility: "entity"}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	store.SetDesiredStatus(pocket.Items[0].LoadIDs[0], StatusRunning)
	load, found := store.GetRuntimeManifest(pocket.Items[0].LoadIDs[0])
	if !found {
		t.Fatal("consumer Load manifest is missing")
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	defer supervisor.peerRouteGateway.Close()
	if err := supervisor.prepareOCIPeerRoutes(load, load.ID, ociLoadServiceID); err == nil {
		t.Fatal("consumer must block until both distributed Item placements produce a route")
	}
	for _, placement := range []LoadPlacement{
		{LoadID: pocket.Items[0].LoadIDs[0], PocketID: pocket.PocketID, ServiceID: "web", EntityID: "entity-prepare-route", TargetNodeID: identity.NodeID, EngineID: EngineDocker, Revision: 1, Status: LoadPlacementPlanned, CreatedAt: now, UpdatedAt: now},
		{LoadID: pocket.Items[1].LoadIDs[0], PocketID: pocket.PocketID, ServiceID: "api", EntityID: "entity-prepare-route", TargetNodeID: "remote-api", EngineID: EnginePodman, Revision: 1, Status: LoadPlacementPlanned, CreatedAt: now, UpdatedAt: now},
	} {
		if err := control.applyLoadPlacement(placement); err != nil {
			t.Fatal(err)
		}
	}
	if err := control.applyLoadObservation(LoadObservation{LoadID: pocket.Items[1].LoadIDs[0], PocketID: pocket.PocketID, ItemID: "api", Kind: PocketItemContainer, ServiceID: "api", EntityID: "entity-prepare-route", NodeID: "remote-api", PlacementRevision: 1, DesiredStatus: StatusRunning, Status: StatusRunning, Health: HealthState{Status: HealthHealthy}, ObservedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := control.RefreshDistributedRouteLeases(pocket.PocketID); err != nil {
		t.Fatal(err)
	}
	enabled := true
	if _, err := control.UpsertEndpoint("remote-api", NodeEndpointInput{Capability: peerGatewayCapability, URL: "https://remote.example/rpc/xallet.peer.v1/route-leases", Enabled: &enabled}); err != nil {
		t.Fatal(err)
	}
	if err := supervisor.prepareOCIPeerRoutes(load, load.ID, ociLoadServiceID); err != nil {
		t.Fatalf("prepare active peer route: %v", err)
	}
	plan := PocketPlan{PocketID: load.ID}
	environment := supervisor.pocketController.pocketRuntimeRouteEnvironment(plan, ociLoadServiceID, nil)
	sensitiveEnvironment := supervisor.pocketController.pocketRuntimeSensitiveEnvironment(plan, ociLoadServiceID, nil)
	hosts := supervisor.pocketController.pocketRouteHosts(plan, ociLoadServiceID)
	routeURL, found := sensitiveEnvironment[routeEnvironmentName("api", "http")]
	if !found || len(environment) != 0 || !strings.Contains(routeURL, "api.prepare.xt") || !strings.Contains(routeURL, "xallet:") || hosts["api.prepare.xt"] != "host-gateway" {
		t.Fatalf("peer route was not injected as sensitive ephemeral runtime state: environment=%#v sensitive=%#v hosts=%#v", environment, sensitiveEnvironment, hosts)
	}
	if _, err := store.GetPocketRuntime(load.ID); err == nil {
		t.Fatal("preparing a peer route must not persist a generated application or its credential")
	}
}
