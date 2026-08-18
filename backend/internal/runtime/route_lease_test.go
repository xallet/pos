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
	if saved.TargetNodeID != value.TargetNodeID || saved.GatewayPort != value.GatewayPort || len(saved.BackendPorts) != 2 {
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
		Endpoint: "http", Protocol: "http", Status: RouteLeaseActive,
		ExpiresAt: time.Now().UTC().Add(time.Minute), UpdatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("upsert route lease: %v", err)
	}
	server := NewServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(t.TempDir(), HostDesktop, store, nil))
	request := httptest.NewRequest(http.MethodGet, "/api/route-leases?pocketId=pocket-api", nil)
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Body.Len() == 0 {
		t.Fatalf("unexpected route lease response: status=%d body=%s", response.Code, response.Body.String())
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
			Protocol: "http", Visibility: "entity", GatewayPort: 18443, BackendPorts: []int{28443},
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
	if leases[0].SourceNodeID != identity.NodeID || leases[0].TargetNodeID != identity.NodeID || leases[0].Revision != record.Revision {
		t.Fatalf("unexpected route ownership: %+v identity=%s", leases[0], identity.NodeID)
	}
}
