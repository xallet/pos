package runtime

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestFailoverPreservesDesiredRunningStateAndRequestsRestoreApproval(t *testing.T) {
	store, control := newRoutingTestStore(t)
	load := Manifest{
		ID: "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee", ServiceID: "recovery-api",
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{
			Kind: DriverOCI, Image: "example/recovery:1", Engine: EnginePlacement{Pin: EngineDocker},
		}}},
	}
	catalog := NewCatalog([]Manifest{load})
	store.catalog = catalog
	if _, err := store.RegisterRuntimeManifest(load); err != nil {
		t.Fatalf("register load: %v", err)
	}
	if _, err := control.PutEntity(EntityInput{ID: "entity-1", DisplayName: "Entity"}); err != nil {
		t.Fatal(err)
	}
	identity, _ := store.LocalIdentity()
	now := time.Now().UTC()
	for _, node := range []NodeRecordInput{
		{NodeID: identity.NodeID, EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: identity.PublicKey, TrustLevel: NodeTrustTrusted, LastSeen: now},
		{NodeID: "recovery-host", EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", TrustLevel: NodeTrustTrusted, LastSeen: now},
	} {
		if _, err := store.UpsertNode(node); err != nil {
			t.Fatal(err)
		}
	}
	current := LoadPlacement{LoadID: load.ID, ServiceID: load.ServiceID, EntityID: "entity-1", TargetNodeID: identity.NodeID, EngineID: EngineDocker, Revision: 1, Status: LoadPlacementPlanned, CreatedAt: now, UpdatedAt: now}
	if err := control.applyLoadPlacement(current); err != nil {
		t.Fatal(err)
	}
	store.SetDesiredStatus(load.ID, StatusRunning)
	for _, inventory := range []HostRuntimeInventory{
		{NodeID: identity.NodeID, EntityID: "entity-1", Engines: []EngineInventory{{EngineID: EngineDocker, Available: true, Health: "degraded"}}, ObservedAt: now},
		{NodeID: "recovery-host", EntityID: "entity-1", Engines: []EngineInventory{{EngineID: EngineDocker, Available: true, Health: "healthy"}}, ObservedAt: now},
	} {
		if err := control.applyHostRuntimeInventory(inventory); err != nil {
			t.Fatal(err)
		}
	}
	grant, err := control.UpsertLoadGrant(LoadGrantInput{Name: "recover", ServiceID: load.ServiceID, Actions: []string{"start"}, Approval: ApprovalEveryTime})
	if err != nil {
		t.Fatal(err)
	}
	server := newLegacyInterfaceTestServer(HostDesktop, catalog, store, NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{}))
	request := httptest.NewRequest(http.MethodPost, "/api/loads/"+load.ID+"/placement/failover", bytes.NewBufferString(`{"grantId":"`+grant.ID+`"}`))
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatalf("expected approval-gated failover, got %d: %s", response.Code, response.Body.String())
	}
	var result LoadFailoverResult
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatalf("decode result: %v", err)
	}
	if result.Placement.TargetNodeID != "recovery-host" || result.Placement.Revision != 2 || result.DesiredStatus != StatusRunning {
		t.Fatalf("unexpected failover result: %+v", result)
	}
	if result.Approval == nil || result.Approval.Status != LoadApprovalPending || result.Command != nil {
		t.Fatalf("expected pending restoration approval without command, got %+v", result)
	}
	if persisted, err := control.GetLoadPlacement(load.ID); err != nil || persisted.TargetNodeID != "recovery-host" {
		t.Fatalf("replacement placement was not preserved: %+v (%v)", persisted, err)
	}
}

func TestLoadPlacementPersistsPocketIdentityInsteadOfReconstructingItLocally(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-1", DisplayName: "Entity"}); err != nil {
		t.Fatal(err)
	}
	identity, _ := store.LocalIdentity()
	if _, err := store.UpsertNode(NodeRecordInput{
		NodeID: identity.NodeID, EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain,
		Placement: NodePlacementDevice, Platform: "desktop", TrustLevel: NodeTrustTrusted,
	}); err != nil {
		t.Fatal(err)
	}
	placement := LoadPlacement{
		LoadID: "56565656-5656-4565-8565-565656565656", PocketID: "67676767-6767-4676-8676-676767676767",
		ServiceID: "worker", EntityID: "entity-1", TargetNodeID: identity.NodeID,
		EngineID: EngineDocker, Revision: 1, Status: LoadPlacementPlanned,
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	if err := control.applyLoadPlacement(placement); err != nil {
		t.Fatal(err)
	}
	stored, err := control.GetLoadPlacement(placement.LoadID)
	if err != nil || stored.PocketID != placement.PocketID {
		t.Fatalf("placement Pocket identity was not durable: %+v (%v)", stored, err)
	}
}

func TestPlacementReplicationRejectsOlderRevisionRegardlessOfTimestamp(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-1", DisplayName: "Entity"}); err != nil {
		t.Fatal(err)
	}
	identity, _ := store.LocalIdentity()
	for _, node := range []NodeRecordInput{
		{NodeID: identity.NodeID, EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", TrustLevel: NodeTrustTrusted},
		{NodeID: "previous-host", EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", TrustLevel: NodeTrustTrusted},
	} {
		if _, err := store.UpsertNode(node); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	current := LoadPlacement{LoadID: "78787878-7878-4787-8787-787878787878", PocketID: "89898989-8989-4989-8989-898989898989", ServiceID: "worker", EntityID: "entity-1", TargetNodeID: identity.NodeID, EngineID: EngineDocker, Revision: 2, Status: LoadPlacementPlanned, CreatedAt: now, UpdatedAt: now}
	if err := control.applyLoadPlacement(current); err != nil {
		t.Fatal(err)
	}
	older := current
	older.TargetNodeID = "previous-host"
	older.Revision = 1
	older.UpdatedAt = now.Add(time.Hour)
	body, err := json.Marshal(older)
	if err != nil {
		t.Fatal(err)
	}
	wins, err := control.replicationEventWins(ReplicationEvent{Kind: "LOAD_PLACEMENT_UPDATED", ResourceID: current.LoadID, Body: body, OccurredAt: older.UpdatedAt})
	if err != nil || wins {
		t.Fatalf("older placement must not win on timestamp: wins=%t err=%v", wins, err)
	}
}

func TestObservationReplicationRejectsOlderPlacementRevision(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-1", DisplayName: "Entity"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpsertNode(NodeRecordInput{NodeID: "target-host", EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", TrustLevel: NodeTrustTrusted}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	current := LoadObservation{LoadID: "abababab-abab-4aba-8aba-abababababab", ServiceID: "worker", EntityID: "entity-1", NodeID: "target-host", PlacementRevision: 2, DesiredStatus: StatusRunning, Status: StatusRunning, Health: HealthState{Status: HealthHealthy}, ObservedAt: now}
	if err := control.applyLoadObservation(current); err != nil {
		t.Fatal(err)
	}
	older := current
	older.PlacementRevision = 1
	older.Status = StatusFailed
	older.ObservedAt = now.Add(time.Hour)
	body, err := json.Marshal(older)
	if err != nil {
		t.Fatal(err)
	}
	wins, err := control.replicationEventWins(ReplicationEvent{Kind: "LOAD_OBSERVATION_UPDATED", ResourceID: loadObservationResourceID(older.LoadID, older.NodeID), Body: body, OccurredAt: older.ObservedAt})
	if err != nil || wins {
		t.Fatalf("older observation must not win on timestamp: wins=%t err=%v", wins, err)
	}
}

func TestLoadLeasePreventsDuplicateExecutionAndAllowsStaleHostFailover(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-1", DisplayName: "Entity"}); err != nil {
		t.Fatal(err)
	}
	identity, _ := store.LocalIdentity()
	_, _ = store.UpsertNode(NodeRecordInput{
		NodeID: identity.NodeID, EntityID: "entity-1",
		NodeKind: NodeKindHost, PeerRole: PeerRoleMain,
		Placement: NodePlacementDevice, Platform: "desktop",
		PublicKey: identity.PublicKey, TrustLevel: NodeTrustTrusted,
		LastSeen: time.Now().UTC(),
	})
	_, _ = store.UpsertNode(NodeRecordInput{
		NodeID: "replacement", EntityID: "entity-1",
		NodeKind: NodeKindHost, PeerRole: PeerRoleMain,
		Placement: NodePlacementRemote, Platform: "linux",
		TrustLevel: NodeTrustTrusted, LastSeen: time.Now().UTC(),
	})
	load := Manifest{
		ID: "99999999-9999-4999-8999-999999999999", ServiceID: "lease-api",
		Hosts: map[HostKind]HostTarget{
			HostDesktop: {
				Enabled: true,
				Driver: &Driver{
					Kind: DriverOCI, Image: "example/lease:1",
					Engine: EnginePlacement{Pin: EngineDocker},
				},
			},
		},
	}
	now := time.Now().UTC()
	current := LoadPlacement{
		LoadID: load.ID, ServiceID: load.ServiceID,
		EntityID: "entity-1", TargetNodeID: identity.NodeID,
		EngineID: EngineDocker, Revision: 1,
		Status: LoadPlacementPlanned, CreatedAt: now, UpdatedAt: now,
	}
	if err := control.applyLoadPlacement(current); err != nil {
		t.Fatal(err)
	}
	lease, acquired, err := control.AcquireLoadLease(load.ID)
	if err != nil || !acquired || lease.HolderNodeID != identity.NodeID {
		t.Fatalf("acquire load lease: lease=%+v acquired=%v err=%v", lease, acquired, err)
	}
	if lease.LoadID != load.ID || lease.PocketID != "" {
		t.Fatalf("expected canonical lease identity: %+v", lease)
	}
	if err := control.ValidateLoadFailover(current); err == nil ||
		!strings.Contains(err.Error(), "lease") {
		t.Fatalf("expected active lease to block failover, got %v", err)
	}
	assessment, err := control.AssessLoadFailover(load.ID)
	if err != nil || assessment.Eligible || !strings.Contains(assessment.Reason, "lease") {
		t.Fatalf("expected blocked failover assessment, assessment=%+v err=%v", assessment, err)
	}
	past := now.Add(-3 * time.Minute)
	if _, err := control.db.Exec(
		`UPDATE execution_leases SET expires_at=?,updated_at=? WHERE action_key=?`,
		timeText(past), timeText(past), loadLeaseActionKey(load.ID),
	); err != nil {
		t.Fatal(err)
	}
	if err := control.applyHostRuntimeInventory(HostRuntimeInventory{
		NodeID: identity.NodeID, EntityID: "entity-1",
		Engines:    []EngineInventory{{EngineID: EngineDocker, Available: true, Health: "degraded"}},
		ObservedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := control.applyLoadObservation(LoadObservation{
		LoadID: load.ID, ServiceID: load.ServiceID,
		EntityID: "entity-1", NodeID: identity.NodeID,
		PlacementRevision: current.Revision,
		DesiredStatus:     StatusRunning, Status: StatusRunning,
		ObservedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := control.ValidateLoadFailover(current); err != nil {
		t.Fatalf("expected degraded placed runtime to permit failover after lease expiry: %v", err)
	}
	assessment, err = control.AssessLoadFailover(load.ID)
	if err != nil || !assessment.Eligible {
		t.Fatalf("expected eligible degraded-runtime assessment, assessment=%+v err=%v", assessment, err)
	}
	if err := control.applyHostRuntimeInventory(HostRuntimeInventory{
		NodeID: identity.NodeID, EntityID: "entity-1",
		Engines:    []EngineInventory{{EngineID: EngineDocker, Available: true, Health: "healthy"}},
		ObservedAt: past,
	}); err != nil {
		t.Fatal(err)
	}
	if err := control.applyHostRuntimeInventory(HostRuntimeInventory{
		NodeID: "replacement", EntityID: "entity-1",
		Engines:    []EngineInventory{{EngineID: EngineDocker, Available: true, Health: "healthy"}},
		ObservedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := control.applyLoadObservation(LoadObservation{
		LoadID: load.ID, ServiceID: load.ServiceID,
		EntityID: "entity-1", NodeID: identity.NodeID,
		PlacementRevision: current.Revision,
		DesiredStatus:     StatusRunning, Status: StatusRunning,
		ObservedAt: past,
	}); err != nil {
		t.Fatal(err)
	}
	if err := control.ValidateLoadFailover(current); err != nil {
		t.Fatalf("expected stale host to permit failover: %v", err)
	}
	replacement, err := control.PlanLoadPlacement(
		load, load.Hosts[HostDesktop].Driver,
		LoadPlacementInput{ExcludeNodeID: current.TargetNodeID},
	)
	if err != nil {
		t.Fatalf("plan replacement: %v", err)
	}
	if replacement.TargetNodeID != "replacement" || replacement.Revision != 2 {
		t.Fatalf("unexpected failover placement: %+v", replacement)
	}
}
