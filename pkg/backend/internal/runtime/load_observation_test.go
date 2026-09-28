package runtime

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLocalLoadObservationRefreshesHeartbeatWithoutStateChange(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatal(err)
	}
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	control.now = func() time.Time { return now }
	if _, err := control.PublishLocalRuntimeInventory(nil); err != nil {
		t.Fatal(err)
	}
	placement := LoadPlacement{
		LoadID: "load-heartbeat", ServiceID: "worker", EntityID: "entity-main", TargetNodeID: identity.NodeID,
		EngineID: EngineDocker, Revision: 1, Status: LoadPlacementPlanned, CreatedAt: now, UpdatedAt: now,
	}
	if err := control.applyLoadPlacement(placement); err != nil {
		t.Fatal(err)
	}
	state := State{LoadID: placement.LoadID, ServiceID: placement.ServiceID, DesiredStatus: StatusRunning, Status: StatusRunning, UpdatedAt: now.Add(-time.Hour)}
	first, changed, err := control.PublishLocalLoadObservation(state)
	if err != nil || !changed || !first.ObservedAt.Equal(now) {
		t.Fatalf("first load observation: value=%+v changed=%t err=%v", first, changed, err)
	}
	now = now.Add(time.Second)
	state.Health = HealthState{Status: HealthUnhealthy, Message: "probe failed"}
	healthChanged, changed, err := control.PublishLocalLoadObservation(state)
	if err != nil || !changed || healthChanged.Health.Status != HealthUnhealthy || !healthChanged.ObservedAt.Equal(now) {
		t.Fatalf("health-only change must publish immediately: value=%+v changed=%t err=%v", healthChanged, changed, err)
	}
	now = now.Add(loadObservationHeartbeat - time.Second)
	unchanged, changed, err := control.PublishLocalLoadObservation(state)
	if err != nil || changed || !unchanged.ObservedAt.Equal(healthChanged.ObservedAt) {
		t.Fatalf("observation must not churn before heartbeat: value=%+v changed=%t err=%v", unchanged, changed, err)
	}
	now = now.Add(2 * time.Second)
	refreshed, changed, err := control.PublishLocalLoadObservation(state)
	if err != nil || !changed || !refreshed.ObservedAt.Equal(now) {
		t.Fatalf("steady load must publish a fresh heartbeat: value=%+v changed=%t err=%v", refreshed, changed, err)
	}
	audit, err := control.ListAudit()
	if err != nil {
		t.Fatal(err)
	}
	changes := 0
	for _, entry := range audit {
		if entry.Kind == "LOAD_OBSERVATION_CHANGED" && entry.ResourceID == placement.LoadID {
			changes++
			if _, exposed := entry.Details["message"]; exposed {
				t.Fatalf("Load observation audit must not expose a diagnostic message: %+v", entry)
			}
		}
	}
	if changes != 2 {
		t.Fatalf("expected initial and health-change Load audits but no heartbeat audit, got %+v", audit)
	}
}

func TestLocalUnplannedLoadObservationIsVisibleAsOperatingHere(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatal(err)
	}
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	control.now = func() time.Time { return now }
	if _, err := control.PublishLocalRuntimeInventory(nil); err != nil {
		t.Fatal(err)
	}
	state := State{LoadID: "browser-proxy", ServiceID: "xallet.browser-use", BuilderPackageID: "package:builder/browser", DesiredStatus: StatusRunning, Status: StatusRunning, Health: HealthState{Status: HealthHealthy}, UpdatedAt: now}
	observation, changed, err := control.PublishLocalLoadObservation(state)
	if err != nil || !changed || observation.EntityID != "entity-main" || observation.NodeID != identity.NodeID || observation.PlacementRevision != 0 {
		t.Fatalf("publish unplanned local Load observation: value=%+v changed=%t err=%v", observation, changed, err)
	}
	entries, err := control.ListComputerMonitorEntries()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Loads.UnplannedLoadCount != 1 || entries[0].Loads.CurrentPlacementLoadCount != 0 || entries[0].Loads.HistoricalLoadCount != 0 || entries[0].Loads.RunningCount != 1 || entries[0].Loads.DesiredRunningCount != 1 {
		t.Fatalf("unplanned local Load must be counted as operating here: %+v", entries)
	}
	views, err := control.ListComputerLoadViews(identity.NodeID)
	if err != nil {
		t.Fatal(err)
	}
	if len(views) != 1 || views[0].BuilderPackageID != state.BuilderPackageID || views[0].PlacementState != ComputerLoadPlacementUnplanned || views[0].CurrentPlacement {
		t.Fatalf("unplanned local Load drill-down: %+v", views)
	}
}

func TestLoadObservationReplicationKeepsHostPrivateDetailsLocal(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatal(err)
	}
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	control.now = func() time.Time { return now }
	if _, err := control.PublishLocalRuntimeInventory(nil); err != nil {
		t.Fatal(err)
	}
	secret := "/private/xallet/diagnostic-token"
	state := State{
		LoadID:           "load-private-observation",
		ServiceID:        "worker",
		BuilderPackageID: "package:builder/python",
		DesiredStatus:    StatusRunning,
		Status:           StatusRunning,
		Message:          "failed to open " + secret,
		Health:           HealthState{Status: HealthUnhealthy, Message: "probe used " + secret},
		Process:          &ProcessState{PID: 4242, Identity: "private-worker", Command: []string{"/private/bin/worker", "--token", secret}},
		VirtualMachine:   &VirtualMachineState{Hypervisor: HypervisorVirtualization, Image: "/private/images/worker.raw", Disk: "/private/disks/worker.img"},
		UpdatedAt:        now,
	}
	if _, changed, err := control.PublishLocalLoadObservation(state); err != nil || !changed {
		t.Fatalf("publish private local Load observation: changed=%t err=%v", changed, err)
	}
	local, err := control.GetLoadObservation(state.LoadID, identity.NodeID)
	if err != nil || local.Message != state.Message || local.BuilderPackageID != state.BuilderPackageID || local.Process == nil || local.VirtualMachine == nil {
		t.Fatalf("local host drill-down must retain its detail: value=%+v err=%v", local, err)
	}
	events, _, err := control.ListReplicationEvents(0, 50)
	if err != nil {
		t.Fatal(err)
	}
	var event *ReplicationEvent
	for index := range events {
		if events[index].Kind == "LOAD_OBSERVATION_UPDATED" && events[index].ResourceID == loadObservationResourceID(state.LoadID, identity.NodeID) {
			event = &events[index]
			break
		}
	}
	if event == nil {
		t.Fatalf("missing replicated Load observation: %+v", events)
	}
	if strings.Contains(string(event.Body), secret) || strings.Contains(string(event.Body), "private-worker") {
		t.Fatalf("replicated Load observation exposed host-private detail: %s", event.Body)
	}
	var replicated LoadObservation
	if err := json.Unmarshal(event.Body, &replicated); err != nil {
		t.Fatal(err)
	}
	if err := validateReplicatedLoadObservation(replicated); err != nil {
		t.Fatalf("published replicated observation must satisfy privacy boundary: %v", err)
	}
	if replicated.Status != StatusRunning || replicated.BuilderPackageID != state.BuilderPackageID || replicated.Health.Status != HealthUnhealthy || replicated.InstanceCount != 1 || !replicated.ObservedAt.Equal(now) {
		t.Fatalf("replication must retain useful operator state: %+v", replicated)
	}
}

func TestReplicatedLoadObservationRejectsHostPrivateDetails(t *testing.T) {
	_, control := newRoutingTestStore(t)
	value := LoadObservation{
		LoadID: "load-private-replication", EntityID: "entity-main", NodeID: "remote-host",
		Message: "private diagnostic", Health: HealthState{Status: HealthUnhealthy}, ObservedAt: time.Now().UTC(),
	}
	body, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	_, err = control.replicationEventWins(ReplicationEvent{
		Kind:       "LOAD_OBSERVATION_UPDATED",
		ResourceID: loadObservationResourceID(value.LoadID, value.NodeID),
		Body:       body,
		OccurredAt: value.ObservedAt,
	})
	if err == nil || !strings.Contains(err.Error(), "host-private") {
		t.Fatalf("private replicated observation must be rejected, got %v", err)
	}
	if err := control.applyReplicatedLoadObservation(value); err == nil || !strings.Contains(err.Error(), "host-private") {
		t.Fatalf("apply path must reject private replicated observation, got %v", err)
	}
}

func TestAuditListsOnlyTheActiveEntity(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatal(err)
	}
	control.audit("entity-main", "LOAD_OBSERVATION_CHANGED", "load-main", nil)
	control.audit("other-entity", "LOAD_OBSERVATION_CHANGED", "load-other", nil)
	entries, err := control.ListAudit()
	if err != nil {
		t.Fatal(err)
	}
	visible := false
	for _, entry := range entries {
		if entry.EntityID != "entity-main" || entry.ResourceID == "load-other" {
			t.Fatalf("active-entity audit list leaked rows: %+v", entries)
		}
		visible = visible || entry.Kind == "LOAD_OBSERVATION_CHANGED" && entry.ResourceID == "load-main"
	}
	if !visible {
		t.Fatalf("active-entity audit list leaked rows: %+v", entries)
	}
}
