package runtime

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestRouteLeaseReplicationRejectsOlderRevision(t *testing.T) {
	_, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-1", DisplayName: "Entity"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	current := RouteLease{ID: "rlease_revision", EntityID: "entity-1", PocketID: "pocket-1", RouteKey: "route-1", SourceNodeID: "node-a", TargetNodeID: "node-b", FromService: "web", ToService: "api", Endpoint: "http", Protocol: "http", Revision: 2, Status: RouteLeaseActive, ExpiresAt: now.Add(time.Minute), CreatedAt: now, UpdatedAt: now}
	if err := control.UpsertRouteLease(current); err != nil {
		t.Fatal(err)
	}
	older := current
	older.Revision = 1
	older.TargetNodeID = "previous-node"
	older.UpdatedAt = now.Add(time.Hour)
	body, err := json.Marshal(older)
	if err != nil {
		t.Fatal(err)
	}
	wins, err := control.replicationEventWins(ReplicationEvent{Kind: "ROUTE_LEASE_UPDATED", ResourceID: current.ID, Body: body, OccurredAt: older.UpdatedAt})
	if err != nil || wins {
		t.Fatalf("older route lease must not win on timestamp: wins=%t err=%v", wins, err)
	}
}

func TestRouteLeasePersistsRenewsReleasesAndReplicates(t *testing.T) {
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
	now := time.Now().UTC()
	value := RouteLease{
		ID:           "rlease_test",
		EntityID:     "entity-main",
		PocketID:     "pocket-main",
		RouteKey:     "route-key",
		SourceNodeID: "node-a",
		TargetNodeID: "node-b",
		FromService:  "web",
		ToService:    "api",
		Endpoint:     "http",
		Hostname:     "api.pocket-main.xt",
		Protocol:     "http",
		GatewayPort:  18080,
		BackendPorts: []int{28080, 28081},
		Revision:     3,
		Status:       RouteLeaseActive,
		ExpiresAt:    now.Add(time.Minute),
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := store.ControlPlane().UpsertRouteLease(value); err != nil {
		t.Fatalf("upsert route lease: %v", err)
	}
	saved, err := store.ControlPlane().GetRouteLease(value.ID)
	if err != nil {
		t.Fatalf("get route lease: %v", err)
	}
	if saved.TargetNodeID != value.TargetNodeID || saved.Hostname != value.Hostname || saved.GatewayPort != value.GatewayPort || len(saved.BackendPorts) != 2 {
		t.Fatalf("route lease was not persisted: %+v", saved)
	}

	if err := store.ControlPlane().UpsertRouteLease(RouteLease{
		ID:           value.ID,
		EntityID:     value.EntityID,
		PocketID:     value.PocketID,
		RouteKey:     value.RouteKey,
		SourceNodeID: value.SourceNodeID,
		TargetNodeID: value.TargetNodeID,
		FromService:  value.FromService,
		ToService:    value.ToService,
		Endpoint:     value.Endpoint,
		Protocol:     value.Protocol,
		GatewayPort:  19080,
		BackendPorts: value.BackendPorts,
		Revision:     4,
		Status:       RouteLeaseActive,
		ExpiresAt:    now.Add(2 * time.Minute),
		CreatedAt:    value.CreatedAt,
		UpdatedAt:    now.Add(time.Second),
	}); err != nil {
		t.Fatalf("renew route lease: %v", err)
	}
	renewed, err := store.ControlPlane().GetRouteLease(value.ID)
	if err != nil || renewed.GatewayPort != 19080 || renewed.Revision != 4 {
		t.Fatalf("route lease was not renewed: value=%+v err=%v", renewed, err)
	}
	if err := store.ControlPlane().ReleasePocketRouteLeases(value.PocketID, nil); err != nil {
		t.Fatalf("release route lease: %v", err)
	}
	released, err := store.ControlPlane().GetRouteLease(value.ID)
	if err != nil || released.Status != RouteLeaseReleased {
		t.Fatalf("route lease was not released: value=%+v err=%v", released, err)
	}

	events, _, err := store.ControlPlane().ListReplicationEvents(0, 100)
	if err != nil {
		t.Fatalf("list replication events: %v", err)
	}
	found := false
	for _, event := range events {
		if event.Kind == "ROUTE_LEASE_UPDATED" && event.ResourceID == value.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("expected route lease replication event")
	}
}

func TestRouteLeaseAPIListsByPocket(t *testing.T) {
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
	if err := store.ControlPlane().UpsertRouteLease(RouteLease{
		ID: "rlease_api", EntityID: "entity-main", PocketID: "pocket-api", RouteKey: "route-api",
		SourceNodeID: "node-a", TargetNodeID: "node-b", FromService: "web", ToService: "api",
		Endpoint: "http", Hostname: "api.pocket-api.xt", Protocol: "http", Status: RouteLeaseActive,
		ExpiresAt: time.Now().UTC().Add(time.Minute), UpdatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("upsert route lease: %v", err)
	}
	server := newLegacyInterfaceTestServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(t.TempDir(), HostDesktop, store, nil))
	request := httptest.NewRequest(http.MethodGet, "/api/route-leases?pocketId=pocket-api&hostname=api.pocket-api.xt", nil)
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Body.Len() == 0 {
		t.Fatalf("unexpected route lease response: status=%d body=%s", response.Code, response.Body.String())
	}
	var result struct {
		RouteLeases []RouteLease `json:"routeLeases"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || len(result.RouteLeases) != 1 || result.RouteLeases[0].Hostname != "api.pocket-api.xt" {
		t.Fatalf("unexpected hostname-filtered route leases: %+v err=%v", result.RouteLeases, err)
	}
}

func TestPocketControllerPublishesRouteLeaseWithNodeOwnership(t *testing.T) {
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
	controller := NewPocketController(store, NewContainerEngineRegistry())
	record := PocketRuntimeRecord{
		ID:       "pocket-controller",
		Revision: 2,
		Plan: PocketPlan{Routes: []PlannedRoute{{
			Network: "private", FromService: "web", ToService: "api", Endpoint: "http",
			Hostname: "api.pocket-controller.xt", Protocol: "http", Visibility: "entity", GatewayPort: 18443, BackendPorts: []int{28443},
		}}},
	}
	if err := controller.refreshRouteLeases(record); err != nil {
		t.Fatalf("publish route lease: %v", err)
	}
	leases, err := store.ControlPlane().ListRouteLeases(record.ID)
	if err != nil || len(leases) != 1 {
		t.Fatalf("list controller route leases: leases=%+v err=%v", leases, err)
	}
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatalf("read local identity: %v", err)
	}
	if leases[0].SourceNodeID != identity.NodeID || leases[0].TargetNodeID != identity.NodeID || leases[0].Hostname != "api.pocket-controller.xt" || leases[0].Revision != record.Revision {
		t.Fatalf("unexpected route ownership: %+v identity=%s", leases[0], identity.NodeID)
	}
}

func TestDistributedPocketRefreshesPeerRouteLeaseFromItemPlacements(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-routes", DisplayName: "Routes"}); err != nil {
		t.Fatal(err)
	}
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	remoteKey := newTestNodeKey(t)
	for _, node := range []NodeRecordInput{
		{NodeID: identity.NodeID, EntityID: "entity-routes", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: identity.PublicKey, TrustLevel: NodeTrustTrusted, LastSeen: now},
		{NodeID: "remote-api", EntityID: "entity-routes", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", PublicKey: remoteKey.publicKey, TrustLevel: NodeTrustTrusted, LastSeen: now},
	} {
		if _, err := store.UpsertNode(node); err != nil {
			t.Fatal(err)
		}
	}
	pocket, err := store.UpsertPocket(PocketInput{
		ID:          "56565656-5656-4565-8565-565656565656",
		Composition: &PocketComposition{Domain: "support.xt", Placement: PocketPlacement{Strategy: "distributed"}},
		Items: []PocketItemInput{
			{ID: "web", Kind: PocketItemContainer, Image: "example/web:1", Connects: []PocketItemConnection{{Item: "api", Endpoint: "http"}}},
			{ID: "api", Kind: PocketItemContainer, Image: "example/api:1", Endpoints: map[string]EndpointSpec{"http": {Target: 8080, Published: 18080, Protocol: "http", Visibility: "entity"}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(pocket.Items) != 2 || len(pocket.Items[0].LoadIDs) != 1 || len(pocket.Items[1].LoadIDs) != 1 {
		t.Fatalf("distributed Item Loads were not materialized: %#v", pocket)
	}
	store.SetDesiredStatus(pocket.Items[0].LoadIDs[0], StatusRunning)
	for _, placement := range []LoadPlacement{
		{LoadID: pocket.Items[0].LoadIDs[0], PocketID: pocket.PocketID, ServiceID: "web", EntityID: "entity-routes", TargetNodeID: identity.NodeID, EngineID: EngineDocker, Revision: 2, Status: LoadPlacementPlanned, CreatedAt: now, UpdatedAt: now},
		{LoadID: pocket.Items[1].LoadIDs[0], PocketID: pocket.PocketID, ServiceID: "api", EntityID: "entity-routes", TargetNodeID: "remote-api", EngineID: EnginePodman, Revision: 3, Status: LoadPlacementPlanned, CreatedAt: now, UpdatedAt: now},
	} {
		if err := control.applyLoadPlacement(placement); err != nil {
			t.Fatal(err)
		}
	}
	if err := control.applyLoadObservation(LoadObservation{
		LoadID: pocket.Items[1].LoadIDs[0], PocketID: pocket.PocketID, ItemID: "api", Kind: PocketItemContainer,
		ServiceID: "api", EntityID: "entity-routes", NodeID: "remote-api", PlacementRevision: 3,
		DesiredStatus: StatusRunning, Status: StatusRunning, Health: HealthState{Status: HealthHealthy}, ObservedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := control.RefreshDistributedRouteLeases(pocket.PocketID); err != nil {
		t.Fatal(err)
	}
	leases, err := control.ListRouteLeases(pocket.PocketID)
	if err != nil || len(leases) != 1 {
		t.Fatalf("distributed route leases = %#v, err=%v", leases, err)
	}
	lease := leases[0]
	if lease.SourceNodeID != identity.NodeID || lease.TargetNodeID != "remote-api" || lease.Hostname != "api.support.xt" || lease.GatewayPort != 18080 || lease.Protocol != "http" || lease.Visibility != "entity" || lease.Status != RouteLeaseActive {
		t.Fatalf("unexpected distributed route lease: %#v", lease)
	}
	if _, err := control.db.Exec(`DELETE FROM load_placements WHERE load_id=?`, pocket.Items[1].LoadIDs[0]); err != nil {
		t.Fatal(err)
	}
	if err := control.RefreshDistributedRouteLeases(pocket.PocketID); err != nil {
		t.Fatal(err)
	}
	released, err := control.GetRouteLease(lease.ID)
	if err != nil || released.Status != RouteLeaseReleased {
		t.Fatalf("missing provider placement must release source route: %#v err=%v", released, err)
	}
}

func TestDistributedRouteLeaseRequiresFreshHealthyProviderObservation(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-route-health", DisplayName: "Route health"}); err != nil {
		t.Fatal(err)
	}
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	control.now = func() time.Time { return now }
	remoteKey := newTestNodeKey(t)
	for _, node := range []NodeRecordInput{
		{NodeID: identity.NodeID, EntityID: "entity-route-health", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: identity.PublicKey, TrustLevel: NodeTrustTrusted, LastSeen: now},
		{NodeID: "remote-api", EntityID: "entity-route-health", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", PublicKey: remoteKey.publicKey, TrustLevel: NodeTrustTrusted, LastSeen: now},
	} {
		if _, err := store.UpsertNode(node); err != nil {
			t.Fatal(err)
		}
	}
	pocket, err := store.UpsertPocket(PocketInput{ID: "58585858-5858-4585-8585-585858585858", Composition: &PocketComposition{Domain: "health.xt", Placement: PocketPlacement{Strategy: "distributed"}}, Items: []PocketItemInput{
		{ID: "web", Kind: PocketItemContainer, Image: "example/web:1", Connects: []PocketItemConnection{{Item: "api", Endpoint: "http"}}},
		{ID: "api", Kind: PocketItemContainer, Image: "example/api:1", Endpoints: map[string]EndpointSpec{"http": {Target: 8080, Published: 18080, Protocol: "http", Visibility: "entity"}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	store.SetDesiredStatus(pocket.Items[0].LoadIDs[0], StatusRunning)
	for _, placement := range []LoadPlacement{
		{LoadID: pocket.Items[0].LoadIDs[0], PocketID: pocket.PocketID, ServiceID: "web", EntityID: "entity-route-health", TargetNodeID: identity.NodeID, EngineID: EngineDocker, Revision: 1, Status: LoadPlacementPlanned, CreatedAt: now, UpdatedAt: now},
		{LoadID: pocket.Items[1].LoadIDs[0], PocketID: pocket.PocketID, ServiceID: "api", EntityID: "entity-route-health", TargetNodeID: "remote-api", EngineID: EnginePodman, Revision: 1, Status: LoadPlacementPlanned, CreatedAt: now, UpdatedAt: now},
	} {
		if err := control.applyLoadPlacement(placement); err != nil {
			t.Fatal(err)
		}
	}
	if err := control.RefreshDistributedRouteLeases(pocket.PocketID); err != nil {
		t.Fatal(err)
	}
	if leases, err := control.ListRouteLeases(pocket.PocketID); err != nil || len(leases) != 0 {
		t.Fatalf("route without provider observation = %#v, err=%v", leases, err)
	}
	providerLoadID := pocket.Items[1].LoadIDs[0]
	if err := control.applyLoadObservation(LoadObservation{LoadID: providerLoadID, PocketID: pocket.PocketID, ItemID: "api", Kind: PocketItemContainer, ServiceID: "api", EntityID: "entity-route-health", NodeID: "remote-api", PlacementRevision: 1, DesiredStatus: StatusRunning, Status: StatusRunning, Health: HealthState{Status: HealthHealthy}, ObservedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := control.RefreshDistributedRouteLeases(pocket.PocketID); err != nil {
		t.Fatal(err)
	}
	leases, err := control.ListRouteLeases(pocket.PocketID)
	if err != nil || len(leases) != 1 || leases[0].Status != RouteLeaseActive {
		t.Fatalf("fresh healthy provider route = %#v, err=%v", leases, err)
	}
	if err := control.applyLoadObservation(LoadObservation{LoadID: providerLoadID, PocketID: pocket.PocketID, ItemID: "api", Kind: PocketItemContainer, ServiceID: "api", EntityID: "entity-route-health", NodeID: "remote-api", PlacementRevision: 1, DesiredStatus: StatusRunning, Status: StatusRunning, Health: HealthState{Status: HealthUnhealthy}, ObservedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := control.RefreshDistributedRouteLeases(pocket.PocketID); err != nil {
		t.Fatal(err)
	}
	if lease, err := control.GetRouteLease(leases[0].ID); err != nil || lease.Status != RouteLeaseReleased {
		t.Fatalf("unhealthy provider must release route: %#v err=%v", lease, err)
	}
	if err := control.applyLoadObservation(LoadObservation{LoadID: providerLoadID, PocketID: pocket.PocketID, ItemID: "api", Kind: PocketItemContainer, ServiceID: "api", EntityID: "entity-route-health", NodeID: "remote-api", PlacementRevision: 1, DesiredStatus: StatusRunning, Status: StatusRunning, Health: HealthState{Status: HealthHealthy}, ObservedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := control.RefreshDistributedRouteLeases(pocket.PocketID); err != nil {
		t.Fatal(err)
	}
	leases, err = control.ListRouteLeases(pocket.PocketID)
	if err != nil || len(leases) != 1 || leases[0].Status != RouteLeaseActive {
		t.Fatalf("recovered provider route = %#v, err=%v", leases, err)
	}
	now = now.Add(loadObservationFailover + time.Second)
	if err := control.RefreshDistributedRouteLeases(pocket.PocketID); err != nil {
		t.Fatal(err)
	}
	if lease, err := control.GetRouteLease(leases[0].ID); err != nil || lease.Status != RouteLeaseReleased {
		t.Fatalf("stale provider must release route: %#v err=%v", lease, err)
	}
	if err := control.applyLoadObservation(LoadObservation{LoadID: providerLoadID, PocketID: pocket.PocketID, ItemID: "api", Kind: PocketItemContainer, ServiceID: "api", EntityID: "entity-route-health", NodeID: "remote-api", PlacementRevision: 1, DesiredStatus: StatusRunning, Status: StatusRunning, Health: HealthState{Status: HealthHealthy}, ObservedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := control.RefreshDistributedRouteLeases(pocket.PocketID); err != nil {
		t.Fatal(err)
	}
	leases, err = control.ListRouteLeases(pocket.PocketID)
	if err != nil || len(leases) != 1 || leases[0].Status != RouteLeaseActive {
		t.Fatalf("fresh provider must reactivate route = %#v, err=%v", leases, err)
	}
	store.SetDesiredStatus(pocket.Items[0].LoadIDs[0], StatusStopped)
	if err := control.RefreshDistributedRouteLeases(pocket.PocketID); err != nil {
		t.Fatal(err)
	}
	if lease, err := control.GetRouteLease(leases[0].ID); err != nil || lease.Status != RouteLeaseReleased {
		t.Fatalf("stopped consumer must release route: %#v err=%v", lease, err)
	}
}
