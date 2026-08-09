package runtime

import (
	"strings"
	"testing"
	"time"
)

func TestWorkloadLeasePreventsDuplicateExecutionAndAllowsStaleHostFailover(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-1", DisplayName: "Entity"}); err != nil {
		t.Fatal(err)
	}
	identity, _ := store.LocalIdentity()
	_, _ = store.UpsertNode(NodeRecordInput{
		NodeID: identity.NodeID, EntityID: "entity-1",
		Roles:     []NodeRole{NodeRoleHost, NodeRoleSync},
		Placement: NodePlacementDevice, Platform: "desktop",
		PublicKey: identity.PublicKey, TrustLevel: NodeTrustTrusted,
		LastSeen: time.Now().UTC(),
	})
	_, _ = store.UpsertNode(NodeRecordInput{
		NodeID: "replacement", EntityID: "entity-1",
		Roles:     []NodeRole{NodeRoleHost, NodeRoleSync},
		Placement: NodePlacementRemote, Platform: "linux",
		TrustLevel: NodeTrustTrusted, LastSeen: time.Now().UTC(),
	})
	workload := Manifest{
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
	current := WorkloadPlacement{
		WorkloadID: workload.ID, ServiceID: workload.ServiceID,
		EntityID: "entity-1", TargetNodeID: identity.NodeID,
		EngineID: EngineDocker, Revision: 1,
		Status: WorkloadPlacementPlanned, CreatedAt: now, UpdatedAt: now,
	}
	if err := control.applyWorkloadPlacement(current); err != nil {
		t.Fatal(err)
	}
	lease, acquired, err := control.AcquireWorkloadLease(workload.ID)
	if err != nil || !acquired || lease.HolderNodeID != identity.NodeID {
		t.Fatalf("acquire workload lease: lease=%+v acquired=%v err=%v", lease, acquired, err)
	}
	if lease.LoadID != workload.ID || lease.PocketID != workload.ID {
		t.Fatalf("expected canonical lease identity: %+v", lease)
	}
	if err := control.ValidateWorkloadFailover(current); err == nil ||
		!strings.Contains(err.Error(), "lease") {
		t.Fatalf("expected active lease to block failover, got %v", err)
	}
	past := now.Add(-3 * time.Minute)
	if _, err := control.db.Exec(
		`UPDATE execution_leases SET expires_at=?,updated_at=? WHERE action_key=?`,
		timeText(past), timeText(past), workloadLeaseActionKey(workload.ID),
	); err != nil {
		t.Fatal(err)
	}
	if err := control.applyHostRuntimeInventory(HostRuntimeInventory{
		NodeID: identity.NodeID, EntityID: "entity-1",
		Engines:    []EngineInventory{{EngineID: EngineDocker, Available: true}},
		ObservedAt: past,
	}); err != nil {
		t.Fatal(err)
	}
	if err := control.applyHostRuntimeInventory(HostRuntimeInventory{
		NodeID: "replacement", EntityID: "entity-1",
		Engines:    []EngineInventory{{EngineID: EngineDocker, Available: true}},
		ObservedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := control.applyWorkloadObservation(WorkloadObservation{
		WorkloadID: workload.ID, ServiceID: workload.ServiceID,
		EntityID: "entity-1", NodeID: identity.NodeID,
		PlacementRevision: current.Revision,
		DesiredStatus:     StatusRunning, Status: StatusRunning,
		ObservedAt: past,
	}); err != nil {
		t.Fatal(err)
	}
	if err := control.ValidateWorkloadFailover(current); err != nil {
		t.Fatalf("expected stale host to permit failover: %v", err)
	}
	replacement, err := control.PlanWorkloadPlacement(
		workload, workload.Hosts[HostDesktop].Driver,
		WorkloadPlacementInput{ExcludeNodeID: current.TargetNodeID},
	)
	if err != nil {
		t.Fatalf("plan replacement: %v", err)
	}
	if replacement.TargetNodeID != "replacement" || replacement.Revision != 2 {
		t.Fatalf("unexpected failover placement: %+v", replacement)
	}
}
