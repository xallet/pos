package runtime

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestComputerInventoryObservationContextIsBoundedAndPreservesCallerDeadline(t *testing.T) {
	ctx, cancel := computerInventoryObservationContext(context.Background())
	defer cancel()
	deadline, found := ctx.Deadline()
	if !found || time.Until(deadline) <= 0 || time.Until(deadline) > defaultComputerInventoryObservationTimeout+time.Second {
		t.Fatalf("expected bounded Computer inventory context, deadline=%v found=%t", deadline, found)
	}

	expected := time.Now().UTC().Add(100 * time.Millisecond)
	caller, callerCancel := context.WithDeadline(context.Background(), expected)
	defer callerCancel()
	observed, observedCancel := computerInventoryObservationContext(caller)
	defer observedCancel()
	actual, found := observed.Deadline()
	if !found || !actual.Equal(expected) {
		t.Fatalf("caller deadline must be preserved: got=%v want=%v", actual, expected)
	}
}

func TestPublishLocalRuntimeInventoryRegistersTrustedHost(t *testing.T) {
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
	inventory, err := store.ControlPlane().PublishLocalRuntimeInventory([]EngineInventory{{
		EngineID:     EngineDocker,
		Available:    true,
		Health:       "healthy",
		Platform:     "linux/amd64",
		Capabilities: []string{"image.oci", "network.tcp"},
		ObservedAt:   time.Now().UTC(),
	}})
	if err != nil {
		t.Fatalf("publish runtime inventory: %v", err)
	}
	if inventory.NodeID == "" || len(inventory.Engines) != 1 {
		t.Fatalf("unexpected runtime inventory: %+v", inventory)
	}
	if inventory.Computer.Schema != computerSchema ||
		inventory.Computer.Platform != runtime.GOOS ||
		inventory.Computer.Architecture != runtime.GOARCH ||
		inventory.Computer.CPUCount < 1 ||
		inventory.Computer.ObservedAt.IsZero() {
		t.Fatalf("expected local node environment observation, got %+v", inventory.Computer)
	}
	if inventory.Computer.Processes.Status == "" || inventory.Computer.Processes.ObservedAt.IsZero() {
		t.Fatalf("expected privacy-safe process observation, got %+v", inventory.Computer.Processes)
	}
	if len(inventory.Objects) != 0 || len(inventory.Computer.Objects) != 0 {
		t.Fatalf("raw host process objects must not enter Computer inventory: inventory=%+v computer=%+v", inventory.Objects, inventory.Computer.Objects)
	}
	if (runtime.GOOS == "darwin" || runtime.GOOS == "linux") && inventory.Computer.MemoryCapacityBytes == 0 {
		t.Fatalf("expected local memory capacity observation on %s, got %+v", runtime.GOOS, inventory.Computer)
	}
	node, ok := store.GetNode(inventory.NodeID)
	if !ok || node.TrustLevel != NodeTrustTrusted || !isMainPeer(node) {
		t.Fatalf("expected trusted local main peer, got %+v", node)
	}
	if !containsString(node.Capabilities, "runtime.oci.docker") {
		t.Fatalf("expected docker runtime capability, got %v", node.Capabilities)
	}
	if !isSynchronizingPeer(node) {
		t.Fatalf("runtime main peer must synchronize control-plane state: %+v", node)
	}
	if !containsRuntimeLayer(inventory.Computer.Packages, ociPackageID(EngineDocker), "oci.containers") {
		t.Fatalf("expected Docker OCI Layer in Computer graph, got %+v", inventory.Computer.Packages)
	}
	for _, manager := range inventory.Computer.Managers {
		if manager.ManagerType == "oci" {
			t.Fatalf("OCI engines must be represented as runtime Layers, got Manager %+v", manager)
		}
	}
	values, err := store.ControlPlane().ListHostRuntimeInventories()
	if err != nil || len(values) != 1 {
		t.Fatalf("list runtime inventories: values=%+v err=%v", values, err)
	}
	if values[0].Computer.Schema != computerSchema || values[0].Computer.Architecture != runtime.GOARCH {
		t.Fatalf("expected persisted node environment, got %+v", values[0].Computer)
	}
	events, _, err := store.ControlPlane().ListReplicationEvents(0, 100)
	if err != nil {
		t.Fatalf("list replication events: %v", err)
	}
	found := false
	for _, event := range events {
		if event.Kind == "HOST_RUNTIME_INVENTORY_UPDATED" && event.ResourceID == inventory.NodeID {
			found = true
		}
	}
	if !found {
		t.Fatal("expected runtime inventory replication event")
	}
}

func TestComputerProcessObservationSerializesOnlyAggregateState(t *testing.T) {
	value := ComputerProcessObservation{Status: "complete", Count: 42, ObservedAt: time.Unix(10, 0).UTC()}
	payload, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"pid", "name", "parent", "path", "argument"} {
		if strings.Contains(strings.ToLower(string(payload)), forbidden) {
			t.Fatalf("process observation leaked %q: %s", forbidden, payload)
		}
	}
}

func TestCoordinatorMaterializesAndReplicatesStaleComputerHealth(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatal(err)
	}
	local, err := control.PublishLocalRuntimeInventory([]EngineInventory{{EngineID: EngineDocker, Available: true, Health: "healthy"}})
	if err != nil {
		t.Fatal(err)
	}
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main", CoordinatorNodeID: identity.NodeID}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpsertNode(NodeRecordInput{NodeID: "remote-computer", EntityID: "entity-main", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", TrustLevel: NodeTrustTrusted, LastSeen: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	remote := HostRuntimeInventory{
		NodeID: "remote-computer", EntityID: "entity-main", ObservedAt: now,
		Engines: []EngineInventory{{EngineID: EnginePodman, Available: true, Health: "healthy"}},
		Computer: Computer{BrowserContexts: []ComputerBrowserContext{{
			ID: "browser-context-remote", ComputerNodeID: "remote-computer", Browser: "google-chrome",
			ManagerID: browserManagerID("google-chrome"), LinkNodeID: "remote-browser-link", Status: "available",
			ObservedAt: now.Add(-browserContextFreshFor - time.Second),
		}}},
	}
	if err := control.applyHostRuntimeInventory(remote); err != nil {
		t.Fatal(err)
	}
	staleAt := now.Add(-runtimeInventoryFreshness - time.Second)
	if _, err := control.db.Exec(`UPDATE host_runtime_inventories SET observed_at=? WHERE node_id=?`, timeText(staleAt), remote.NodeID); err != nil {
		t.Fatal(err)
	}
	if err := control.RefreshObservedComputerHealth(); err != nil {
		t.Fatal(err)
	}
	persisted, err := control.persistedComputerHealth(remote.NodeID)
	if err != nil || persisted.Status != "stale" || persisted.InventoryFresh {
		t.Fatalf("coordinator must persist stale remote health: health=%+v err=%v", persisted, err)
	}
	audit, err := control.ListAudit()
	if err != nil {
		t.Fatal(err)
	}
	foundAudit := false
	for _, entry := range audit {
		if entry.Kind == "COMPUTER_HEALTH_CHANGED" && entry.ResourceID == remote.NodeID {
			foundAudit = true
			break
		}
	}
	if !foundAudit {
		t.Fatal("expected stale Computer health audit")
	}
	remoteView, err := control.GetHostRuntimeInventory(remote.NodeID)
	if err != nil || len(remoteView.Computer.BrowserContexts) != 1 || remoteView.Computer.BrowserContexts[0].Status != "stale" {
		t.Fatalf("coordinator must materialize stale remote browser context: inventory=%+v err=%v", remoteView.Computer.BrowserContexts, err)
	}
	foundBrowserAudit := false
	for _, entry := range audit {
		if entry.Kind == "BROWSER_CONTEXT_STALE" && entry.ResourceID == "browser-context-remote" {
			foundBrowserAudit = true
			break
		}
	}
	if !foundBrowserAudit {
		t.Fatal("expected stale remote browser context audit")
	}
	events, _, err := control.ListReplicationEvents(0, 500)
	if err != nil {
		t.Fatal(err)
	}
	foundReplication := false
	for _, event := range events {
		if event.Kind != "HOST_RUNTIME_INVENTORY_UPDATED" || event.ResourceID != remote.NodeID {
			continue
		}
		var value HostRuntimeInventory
		if err := json.Unmarshal(event.Body, &value); err == nil && value.Computer.Health.Status == "stale" {
			foundReplication = true
			break
		}
	}
	if !foundReplication {
		t.Fatal("expected stale Computer health replication snapshot")
	}
	if _, err := control.db.Exec(`UPDATE host_runtime_inventories SET observed_at=? WHERE node_id=?`, timeText(time.Now().UTC()), remote.NodeID); err != nil {
		t.Fatal(err)
	}
	if err := control.RefreshObservedComputerHealth(); err != nil {
		t.Fatal(err)
	}
	persisted, err = control.persistedComputerHealth(remote.NodeID)
	if err != nil || persisted.Status != "healthy" || !persisted.InventoryFresh {
		t.Fatalf("coordinator must persist recovered remote health: health=%+v err=%v", persisted, err)
	}
	audit, err = control.ListAudit()
	if err != nil {
		t.Fatal(err)
	}
	transitions := 0
	for _, entry := range audit {
		if entry.Kind == "COMPUTER_HEALTH_CHANGED" && entry.ResourceID == remote.NodeID {
			transitions++
		}
	}
	if transitions < 2 {
		t.Fatalf("expected stale and recovered Computer health audits, got %d", transitions)
	}
	if local.NodeID != identity.NodeID {
		t.Fatalf("unexpected local Computer identity: %+v", local)
	}
}

func TestComputerInventoryUsesControlPlaneClockForFreshness(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 8, 18, 12, 0, 0, 0, time.UTC)
	control.now = func() time.Time { return now }
	inventory, err := control.PublishLocalRuntimeInventory([]EngineInventory{{EngineID: EnginePodman, Available: true, Health: "healthy"}})
	if err != nil {
		t.Fatal(err)
	}
	if !inventory.ObservedAt.Equal(now) || !inventory.Computer.Health.ObservedAt.Equal(now) || !inventory.Computer.Health.InventoryFresh {
		t.Fatalf("published inventory must use the control-plane clock: %+v", inventory)
	}
	now = now.Add(runtimeInventoryFreshness + time.Second)
	observed, err := control.GetHostRuntimeInventory(inventory.NodeID)
	if err != nil {
		t.Fatal(err)
	}
	if observed.Computer.Health.Status != "stale" || observed.Computer.Health.InventoryFresh || observed.Computer.Health.ObservedAt != inventory.ObservedAt {
		t.Fatalf("read inventory must evaluate freshness against the control-plane clock: %+v", observed.Computer.Health)
	}
}

func TestComputerOCILayersExposeEngineIdentity(t *testing.T) {
	now := time.Now().UTC()
	layers := computerOCIPackages([]EngineInventory{
		{EngineID: EnginePodman, Available: true, Health: "healthy", Version: "5.4.0", Capabilities: []string{"image.oci"}, ObservedAt: now},
		{EngineID: EngineDocker, Available: false, Error: "not installed", ObservedAt: now},
	}, now)
	if len(layers) != 1 || layers[0].ID != ociPackageID(EnginePodman) || layers[0].RuntimeID != EnginePodman || !containsString(layers[0].Capabilities, "oci.containers") {
		t.Fatalf("unexpected OCI Layers: %+v", layers)
	}
}

func containsRuntimeManager(values []HostRuntimeManager, id, managerType string) bool {
	for _, value := range values {
		if value.ID == id && value.ManagerType == managerType {
			return true
		}
	}
	return false
}

func containsRuntimeLayer(values []HostRuntimePackage, id, capability string) bool {
	for _, value := range values {
		if value.ID == id && containsString(value.Capabilities, capability) {
			return true
		}
	}
	return false
}

func containsRuntimeRelation(values []HostRuntimeRelation, from, to, kind string) bool {
	for _, value := range values {
		if value.From == from && value.To == to && value.Kind == kind {
			return true
		}
	}
	return false
}

func TestComputerAPIReadsPersistedHostEnvironment(t *testing.T) {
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
	inventory, err := store.ControlPlane().PublishLocalRuntimeInventory(nil)
	if err != nil {
		t.Fatalf("publish runtime inventory: %v", err)
	}
	inventory.Computer.OCIResourceObservation = ComputerOCIResourceObservation{Complete: true, ContainerComplete: true, NetworkComplete: true, VolumeComplete: true, ObservedAt: time.Now().UTC()}
	if err := store.ControlPlane().applyHostRuntimeInventory(inventory); err != nil {
		t.Fatalf("persist OCI resource observation: %v", err)
	}
	server := NewServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{}))
	request := httptest.NewRequest(http.MethodGet, "/api/nodes/"+inventory.NodeID, nil)
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("expected environment status 200, got %d: %s", response.Code, response.Body.String())
	}
	var detail NodeTopologyDetail
	if err := json.Unmarshal(response.Body.Bytes(), &detail); err != nil {
		t.Fatalf("decode node detail response: %v", err)
	}
	if detail.NodeID != inventory.NodeID || detail.Computer == nil || detail.Computer.Schema != computerSchema || detail.Computer.Platform != runtime.GOOS {
		t.Fatalf("unexpected node detail API response: %+v", detail)
	}
	var wire map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &wire); err != nil {
		t.Fatalf("decode raw node detail response: %v", err)
	}
	computer, ok := wire["computer"].(map[string]any)
	if !ok {
		t.Fatalf("missing Computer payload: %+v", wire)
	}
	if _, ok := computer["ociResourceObservation"]; !ok {
		t.Fatalf("Computer API must expose ociResourceObservation: %+v", computer)
	}
	if _, ok := computer["containerObservation"]; ok {
		t.Fatalf("Computer API must not expose retired containerObservation: %+v", computer)
	}
	legacy := httptest.NewRequest(http.MethodGet, "/api/nodes/"+inventory.NodeID+"/computer", nil)
	legacyResponse := httptest.NewRecorder()
	server.Routes().ServeHTTP(legacyResponse, legacy)
	if legacyResponse.Code != http.StatusNotFound {
		t.Fatalf("expected removed standalone Computer endpoint to return 404, got %d", legacyResponse.Code)
	}
}

func TestComputerMonitorAPIListsFreshStaleAndUnknownHosts(t *testing.T) {
	store, err := NewPersistentStore(
		HostDesktop,
		NewCatalog(nil),
		filepath.Join(t.TempDir(), ".xallet", "state.json"),
	)
	if err != nil {
		t.Fatalf("create persistent store: %v", err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatalf("configure entity: %v", err)
	}
	local, err := control.PublishLocalRuntimeInventory([]EngineInventory{{EngineID: EnginePodman, Available: true, Health: "healthy"}})
	if err != nil {
		t.Fatalf("publish local Computer: %v", err)
	}
	now := time.Now().UTC()
	for _, input := range []NodeRecordInput{
		{NodeID: "host-stale", EntityID: "entity-main", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", TrustLevel: NodeTrustTrusted, LastSeen: now},
		{NodeID: "host-unknown", EntityID: "entity-main", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "windows", TrustLevel: NodeTrustPaired, LastSeen: now},
		{NodeID: "link-ignored", EntityID: "entity-main", PeerRole: PeerRoleLink, Placement: NodePlacementDevice, Platform: "chrome", TrustLevel: NodeTrustTrusted, LastSeen: now},
	} {
		if _, err := store.UpsertNode(input); err != nil {
			t.Fatalf("register node %s: %v", input.NodeID, err)
		}
	}
	if err := control.applyHostRuntimeInventory(HostRuntimeInventory{
		Schema: "xallet.runtime.inventory.v1", NodeID: "host-stale", EntityID: "entity-main", Computer: Computer{Schema: computerSchema},
		Engines:    []EngineInventory{{EngineID: EngineDocker, Available: true, Health: "healthy", ObservedAt: now}},
		ObservedAt: now.Add(-runtimeInventoryFreshness - time.Second),
	}); err != nil {
		t.Fatalf("publish stale Computer inventory: %v", err)
	}
	for _, observation := range []LoadObservation{
		{LoadID: "load-local", PocketID: "pocket-local", ItemID: "worker", Kind: PocketItemContainer, ServiceID: "worker", EntityID: "entity-main", NodeID: local.NodeID, PlacementRevision: 1, DesiredStatus: StatusRunning, Status: StatusRunning, Health: HealthState{Status: HealthHealthy}, ObservedAt: now},
		{LoadID: "load-remote", ServiceID: "worker", EntityID: "entity-main", NodeID: "host-stale", DesiredStatus: StatusRunning, Status: StatusBlocked, Health: HealthState{Status: HealthUnhealthy}, ObservedAt: now.Add(-loadObservationFailover - time.Second)},
	} {
		if err := control.applyLoadObservation(observation); err != nil {
			t.Fatalf("publish Computer Load observation: %v", err)
		}
	}
	if err := control.applyLoadPlacement(LoadPlacement{LoadID: "load-local", PocketID: "pocket-local", ServiceID: "worker", EntityID: "entity-main", TargetNodeID: local.NodeID, EngineID: EnginePodman, Revision: 1, Status: LoadPlacementPlanned, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatalf("plan local Computer Load: %v", err)
	}
	// load-remote was previously observed on host-stale. Its current revision
	// has moved to the local Computer, so host-stale must retain only a
	// historical diagnostic observation rather than current blocked work.
	if err := control.applyLoadPlacement(LoadPlacement{LoadID: "load-remote", ServiceID: "worker", EntityID: "entity-main", TargetNodeID: local.NodeID, EngineID: EnginePodman, Revision: 2, Status: LoadPlacementPlanned, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatalf("move remote Computer Load: %v", err)
	}
	server := NewServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{}))
	request := httptest.NewRequest(http.MethodGet, "/api/computers", nil)
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("expected Computer monitor status 200, got %d: %s", response.Code, response.Body.String())
	}
	var payload struct {
		Computers []ComputerMonitorEntry `json:"computers"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode Computer monitor: %v", err)
	}
	if len(payload.Computers) != 3 {
		t.Fatalf("expected local, stale, and unknown host Computers, got %+v", payload.Computers)
	}
	byNodeID := make(map[string]ComputerMonitorEntry, len(payload.Computers))
	for _, entry := range payload.Computers {
		byNodeID[entry.NodeID] = entry
	}
	if entry := byNodeID[local.NodeID]; entry.Health.Status != "healthy" || !entry.Health.InventoryFresh || entry.Health.AvailableRuntimeCount != 1 || entry.Health.ReadyRuntimeCount != 1 || !entry.Health.PlacementReady {
		t.Fatalf("fresh local Computer monitor entry: %+v", entry)
	}
	if entry := byNodeID[local.NodeID]; entry.Loads.ObservedLoadCount != 1 || entry.Loads.CurrentPlacementLoadCount != 1 || entry.Loads.HistoricalLoadCount != 0 || entry.Loads.FreshLoadCount != 1 || entry.Loads.RunningCount != 1 || entry.Loads.DesiredRunningCount != 1 || entry.Loads.UnhealthyCount != 0 {
		t.Fatalf("fresh local Computer Load monitor entry: %+v", entry.Loads)
	}
	if entry := byNodeID["host-stale"]; entry.Health.Status != "stale" || entry.Health.InventoryFresh || entry.Health.PlacementReady || len(entry.Health.PlacementReasons) != 1 || entry.ObservedAt.IsZero() {
		t.Fatalf("stale Computer monitor entry: %+v", entry)
	}
	if entry := byNodeID["host-stale"]; entry.Loads.ObservedLoadCount != 1 || entry.Loads.CurrentPlacementLoadCount != 0 || entry.Loads.HistoricalLoadCount != 1 || entry.Loads.StaleLoadCount != 1 || entry.Loads.BlockedCount != 0 || entry.Loads.UnhealthyCount != 0 {
		t.Fatalf("stale Computer Load monitor entry: %+v", entry.Loads)
	}
	if entry := byNodeID["host-unknown"]; entry.Health.Status != "unknown" || entry.Health.InventoryFresh || entry.Health.PlacementReady || len(entry.Health.Reasons) != 1 || len(entry.Health.PlacementReasons) != 1 {
		t.Fatalf("unknown Computer monitor entry: %+v", entry)
	}
	if _, found := byNodeID["link-ignored"]; found {
		t.Fatalf("link node must not appear as a Computer monitor entry: %+v", byNodeID["link-ignored"])
	}
	request = httptest.NewRequest(http.MethodGet, "/api/nodes/"+local.NodeID+"/loads", nil)
	response = httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("expected Computer Load drill-down status 200, got %d: %s", response.Code, response.Body.String())
	}
	var loadPayload struct {
		NodeID string             `json:"nodeId"`
		Loads  []ComputerLoadView `json:"loads"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &loadPayload); err != nil {
		t.Fatalf("decode Computer Load drill-down: %v", err)
	}
	if loadPayload.NodeID != local.NodeID || len(loadPayload.Loads) != 1 || loadPayload.Loads[0].LoadID != "load-local" || loadPayload.Loads[0].PocketID != "pocket-local" || !loadPayload.Loads[0].Fresh || !loadPayload.Loads[0].CurrentPlacement || loadPayload.Loads[0].Failover == nil || loadPayload.Loads[0].Health != HealthHealthy {
		t.Fatalf("unexpected Computer Load drill-down: %+v", loadPayload)
	}
	request = httptest.NewRequest(http.MethodGet, "/api/nodes/host-stale/loads", nil)
	response = httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("expected historical Computer Load drill-down status 200, got %d: %s", response.Code, response.Body.String())
	}
	var historicalPayload struct {
		Loads []ComputerLoadView `json:"loads"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &historicalPayload); err != nil {
		t.Fatalf("decode historical Computer Load drill-down: %v", err)
	}
	if len(historicalPayload.Loads) != 1 || historicalPayload.Loads[0].LoadID != "load-remote" || historicalPayload.Loads[0].Fresh || historicalPayload.Loads[0].CurrentPlacement || historicalPayload.Loads[0].Failover != nil {
		t.Fatalf("historical observation must not be presented as a current placement: %+v", historicalPayload.Loads)
	}
}

func TestLocalComputerInventoryRefreshWakesPocketReconciliation(t *testing.T) {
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
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	server := NewServer(HostDesktop, NewCatalog(nil), store, supervisor)
	request := httptest.NewRequest(http.MethodPut, "/api/inventories/local", nil)
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("expected local inventory refresh status 200, got %d: %s", response.Code, response.Body.String())
	}
	select {
	case <-supervisor.reconcileWake:
		// Expected: the next reconciliation sees the new Computer state now.
	default:
		t.Fatal("local Computer inventory refresh must wake Pocket reconciliation")
	}
}

func TestEngineProbeRefreshWakesPocketReconciliation(t *testing.T) {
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
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetOCIRuntime(NewEngineRegistry(staticEngineProbe{inventory: EngineInventory{EngineID: EngineDocker, Available: true, Health: "healthy"}}), NewContainerEngineRegistry())
	server := NewServer(HostDesktop, NewCatalog(nil), store, supervisor)
	request := httptest.NewRequest(http.MethodPost, "/api/engines/probe", nil)
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("expected engine probe status 200, got %d: %s", response.Code, response.Body.String())
	}
	select {
	case <-supervisor.reconcileWake:
		// Expected: the refreshed engine state is acted on immediately.
	default:
		t.Fatal("engine probe refresh must wake Pocket reconciliation")
	}
}

func TestEngineProbeRejectsUnpersistedComputerObservation(t *testing.T) {
	store, err := NewPersistentStore(
		HostDesktop,
		NewCatalog(nil),
		filepath.Join(t.TempDir(), ".xallet", "state.json"),
	)
	if err != nil {
		t.Fatalf("create persistent store: %v", err)
	}
	defer store.ControlPlane().Close()
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetOCIRuntime(NewEngineRegistry(staticEngineProbe{inventory: EngineInventory{EngineID: EngineDocker, Available: true, Health: "healthy"}}), NewContainerEngineRegistry())
	server := NewServer(HostDesktop, NewCatalog(nil), store, supervisor)
	request := httptest.NewRequest(http.MethodPost, "/api/engines/probe", nil)
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusInternalServerError || !strings.Contains(response.Body.String(), "refresh Computer inventory") {
		t.Fatalf("engine probe must reject an unpersisted Computer observation: status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestRecordVerifiedServiceLayerPersistsPortableObservation(t *testing.T) {
	service := Manifest{ID: "service-acme", ServiceID: "xallet.host.acme-cli", Capabilities: []string{"runtime.acme-cli"}, Hosts: map[HostKind]HostTarget{
		HostDesktop: {Enabled: true, Driver: &Driver{Kind: DriverScriptedLoad, Binary: "acme"}},
	}}
	store, err := NewPersistentStore(HostDesktop, NewCatalog([]Manifest{service}), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatalf("create persistent store: %v", err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatalf("configure entity: %v", err)
	}
	inventory, err := control.PublishLocalRuntimeInventory(nil)
	if err != nil {
		t.Fatalf("publish runtime inventory: %v", err)
	}
	binDir := t.TempDir()
	binary := filepath.Join(binDir, "acme")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\necho acme 1.2.3\n"), 0o755); err != nil {
		t.Fatalf("write service binary: %v", err)
	}
	t.Setenv("PATH", binDir)
	if err := control.RecordVerifiedServiceLayer(context.Background(), "xallet.host.acme-cli", []string{"runtime.acme-cli", "host.package.acme"}, "acme"); err != nil {
		t.Fatalf("record service package: %v", err)
	}
	if _, err := control.PublishLocalRuntimeInventory(nil); err != nil {
		t.Fatalf("refresh service layer inventory: %v", err)
	}
	updated, err := control.GetHostRuntimeInventory(inventory.NodeID)
	if err != nil {
		t.Fatalf("get updated inventory: %v", err)
	}
	for _, layer := range updated.Packages {
		if layer.ID != "package:service/xallet.host.acme-cli" {
			continue
		}
		if layer.Version != "acme 1.2.3" || len(layer.Capabilities) != 1 || layer.Capabilities[0] != "runtime.acme-cli" || layer.ManagerID != "" {
			t.Fatalf("unexpected service Layer observation: %+v", layer)
		}
		return
	}
	t.Fatalf("service Layer not persisted: %+v", updated.Packages)
}

func TestBrowserLinkAvailabilityAttachesToHostEnvironment(t *testing.T) {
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
	inventory, err := store.ControlPlane().PublishLocalRuntimeInventory(nil)
	if err != nil {
		t.Fatalf("publish runtime inventory: %v", err)
	}
	inventory.Managers = append(inventory.Managers, HostRuntimeManager{
		Schema: "xallet.runtime.manager.v1", ID: browserManagerID("google-chrome"), Name: "Google Chrome",
		ManagerType: "browser", Capabilities: []string{"browser.runtime"}, Ownership: "observed", ObservedAt: time.Now().UTC(),
	})
	if err := store.ControlPlane().applyHostRuntimeInventory(inventory); err != nil {
		t.Fatalf("record browser manager: %v", err)
	}
	if _, err := store.UpsertNode(NodeRecordInput{
		NodeID: "browser-link-1", EntityID: "entity-main", PeerRole: PeerRoleLink,
		Placement: NodePlacementDevice, Platform: "chrome",
		Capabilities: []string{"browser.context", "browser.tabs", "browser.scripting"},
		TrustLevel:   NodeTrustPaired,
	}); err != nil {
		t.Fatalf("register browser link node: %v", err)
	}
	server := NewServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{}))
	body, _ := json.Marshal(SyncEventBatchInput{
		SourceNodeID: "browser-link-1",
		Events: []ControlEvent{{
			ID: "browser-availability-1", EntityID: "entity-main", NodeID: "browser-link-1",
			Kind: ControlEventBrowserContextAvailable,
			Payload: map[string]any{
				"browser":      "chrome",
				"capabilities": []string{"browser.context", "browser.tabs", "browser.screenshot"},
			},
			OccurredAt: time.Now().UTC(),
		}},
	})
	request := httptest.NewRequest(http.MethodPost, "/api/sync/events", bytes.NewReader(body))
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("expected availability event status 201, got %d: %s", response.Code, response.Body.String())
	}
	updated, err := store.ControlPlane().GetHostRuntimeInventory(inventory.NodeID)
	if err != nil {
		t.Fatalf("read host environment: %v", err)
	}
	if len(updated.Computer.BrowserContexts) != 1 {
		t.Fatalf("expected one browser context attachment, got %+v", updated.Computer.BrowserContexts)
	}
	context := updated.Computer.BrowserContexts[0]
	if context.Browser != "google-chrome" || context.ManagerID != browserManagerID("google-chrome") || context.ComputerNodeID != inventory.NodeID || context.LinkNodeID != "browser-link-1" || context.Status != "available" ||
		len(context.Capabilities) != 2 || context.Capabilities[0] != "browser.context" || context.Capabilities[1] != "browser.tabs" {
		t.Fatalf("unexpected browser context attachment: %+v", context)
	}
}

func TestPlanLoadPlacementUsesTrustedCompatibleHost(t *testing.T) {
	load := Manifest{
		ID:        "33333333-3333-4333-8333-333333333333",
		ServiceID: "example-api",
		Hosts: map[HostKind]HostTarget{
			HostDesktop: {
				Enabled: true,
				Driver: &Driver{
					Kind:  DriverOCI,
					Image: "example/api:1",
					Engine: EnginePlacement{
						Pin:     EngineDocker,
						Require: []string{"image.oci"},
					},
				},
			},
		},
	}
	catalog := NewCatalog([]Manifest{load})
	store, err := NewPersistentStore(
		HostDesktop,
		catalog,
		filepath.Join(t.TempDir(), ".xallet", "state.json"),
	)
	if err != nil {
		t.Fatalf("create persistent store: %v", err)
	}
	defer store.ControlPlane().Close()
	if _, err := store.ControlPlane().PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatalf("configure entity: %v", err)
	}
	inventory, err := store.ControlPlane().PublishLocalRuntimeInventory([]EngineInventory{{
		EngineID:     EngineDocker,
		Available:    true,
		Health:       "healthy",
		Capabilities: []string{"image.oci"},
		ObservedAt:   time.Now().UTC(),
	}})
	if err != nil {
		t.Fatalf("publish runtime inventory: %v", err)
	}
	driver := load.Hosts[HostDesktop].Driver
	placement, err := store.ControlPlane().PlanLoadPlacement(
		load,
		driver,
		LoadPlacementInput{PreferredNodeID: inventory.NodeID},
	)
	if err != nil {
		t.Fatalf("plan load placement: %v", err)
	}
	if placement.TargetNodeID != inventory.NodeID || placement.EngineID != EngineDocker {
		t.Fatalf("unexpected load placement: %+v", placement)
	}
	if placement.Status != LoadPlacementPlanned || placement.Revision != 1 {
		t.Fatalf("unexpected placement state: %+v", placement)
	}
	if placement.LoadID != load.ID || placement.PocketID == "" || placement.PocketID == load.ID {
		t.Fatalf("expected canonical load/pocket identity: %+v", placement)
	}
	saved, err := store.ControlPlane().GetLoadPlacement(load.ID)
	if err != nil || saved.TargetNodeID != inventory.NodeID {
		t.Fatalf("load saved load placement: value=%+v err=%v", saved, err)
	}
	events, _, err := store.ControlPlane().ListReplicationEvents(0, 100)
	if err != nil {
		t.Fatalf("list replication events: %v", err)
	}
	found := false
	for _, event := range events {
		if event.Kind == "LOAD_PLACEMENT_UPDATED" && event.ResourceID == load.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("expected load placement replication event")
	}
}

func TestPlanLoadPlacementRejectsDegradedRuntime(t *testing.T) {
	load := Manifest{
		ID:        "44444444-4444-4444-8444-444444444440",
		ServiceID: "degraded-runtime-api",
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{
			Kind: DriverOCI, Image: "example/api:1", Engine: EnginePlacement{Pin: EnginePodman},
		}}},
	}
	store, err := NewPersistentStore(HostDesktop, NewCatalog([]Manifest{load}), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatalf("create persistent store: %v", err)
	}
	defer store.ControlPlane().Close()
	if _, err := store.ControlPlane().PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatalf("configure entity: %v", err)
	}
	if _, err := store.ControlPlane().PublishLocalRuntimeInventory([]EngineInventory{{
		EngineID: EnginePodman, Available: true, Health: "degraded", Capabilities: []string{"image.oci"}, ObservedAt: time.Now().UTC(),
	}}); err != nil {
		t.Fatalf("publish runtime inventory: %v", err)
	}
	_, err = store.ControlPlane().PlanLoadPlacement(load, load.Hosts[HostDesktop].Driver, LoadPlacementInput{})
	if err == nil || !strings.Contains(err.Error(), "no trusted host has a fresh compatible runtime inventory") || !strings.Contains(err.Error(), "pinned engine podman is degraded") {
		t.Fatalf("expected degraded runtime to be rejected by placement, got %v", err)
	}
}

func TestPlanLoadPlacementUsesControlPlaneClockForInventoryFreshness(t *testing.T) {
	load := Manifest{
		ID:        "44444444-4444-4444-8444-444444444442",
		ServiceID: "clocked-placement-api",
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{
			Kind: DriverOCI, Image: "example/api:1", Engine: EnginePlacement{Pin: EnginePodman},
		}}},
	}
	store, err := NewPersistentStore(HostDesktop, NewCatalog([]Manifest{load}), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatalf("configure entity: %v", err)
	}
	now := time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)
	control.now = func() time.Time { return now }
	if _, err := control.PublishLocalRuntimeInventory([]EngineInventory{{
		EngineID: EnginePodman, Available: true, Health: "healthy", Capabilities: []string{"image.oci"},
	}}); err != nil {
		t.Fatalf("publish inventory: %v", err)
	}
	placement, err := control.PlanLoadPlacement(load, load.Hosts[HostDesktop].Driver, LoadPlacementInput{})
	if err != nil {
		t.Fatalf("fresh inventory must be evaluated against control-plane clock: %v", err)
	}
	if !placement.CreatedAt.Equal(now) || !placement.UpdatedAt.Equal(now) {
		t.Fatalf("placement timestamps must use control-plane clock: %+v", placement)
	}
	now = now.Add(runtimeInventoryFreshness + time.Second)
	if _, err := control.PlanLoadPlacement(load, load.Hosts[HostDesktop].Driver, LoadPlacementInput{}); err == nil || !strings.Contains(err.Error(), "stale runtime inventory") {
		t.Fatalf("stale inventory must be rejected against control-plane clock, got %v", err)
	}
}

func TestPlanLoadPlacementPrefersLowerManagedComputerPressure(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatal(err)
	}
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, node := range []NodeRecordInput{
		{NodeID: identity.NodeID, EntityID: "entity-main", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: identity.PublicKey, TrustLevel: NodeTrustTrusted, LastSeen: now},
		{NodeID: "remote-low-pressure", EntityID: "entity-main", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", TrustLevel: NodeTrustTrusted, LastSeen: now},
	} {
		if _, err := store.UpsertNode(node); err != nil {
			t.Fatal(err)
		}
	}
	for _, inventory := range []HostRuntimeInventory{
		{
			NodeID: identity.NodeID, EntityID: "entity-main", ObservedAt: now, Computer: Computer{OCIResourceObservation: ComputerOCIResourceObservation{Complete: true, ContainerComplete: true, NetworkComplete: true, VolumeComplete: true, ObservedAt: now}},
			Engines: []EngineInventory{{EngineID: EngineDocker, Available: true, Health: "healthy", Capabilities: []string{"image.oci", "container.metrics"}}},
			Objects: []HostRuntimeObject{{Kind: HostRuntimeKindContainer, Source: "xallet-runtime", Ownership: "managed", CPUPercent: 83, MemoryBytes: 2 * 1024 * 1024 * 1024, CPUObserved: true, MemoryObserved: true}},
		},
		{
			NodeID: "remote-low-pressure", EntityID: "entity-main", ObservedAt: now, Computer: Computer{OCIResourceObservation: ComputerOCIResourceObservation{Complete: true, ContainerComplete: true, NetworkComplete: true, VolumeComplete: true, ObservedAt: now}},
			Engines: []EngineInventory{{EngineID: EngineDocker, Available: true, Health: "healthy", Capabilities: []string{"image.oci", "container.metrics"}}},
			Objects: []HostRuntimeObject{{Kind: HostRuntimeKindContainer, Source: "xallet-runtime", Ownership: "managed", CPUPercent: 4, MemoryBytes: 64 * 1024 * 1024, CPUObserved: true, MemoryObserved: true}},
		},
	} {
		if err := control.applyHostRuntimeInventory(inventory); err != nil {
			t.Fatal(err)
		}
	}
	load := Manifest{ID: "44444444-4444-4444-8444-444444444441", ServiceID: "pressure-aware-api", Hosts: map[HostKind]HostTarget{
		HostDesktop: {Enabled: true, Driver: &Driver{Kind: DriverOCI, Image: "example/api:1", Engine: EnginePlacement{Pin: EngineDocker}}},
	}}
	placement, err := control.PlanLoadPlacement(load, load.Hosts[HostDesktop].Driver, LoadPlacementInput{})
	if err != nil {
		t.Fatal(err)
	}
	if placement.TargetNodeID != "remote-low-pressure" {
		t.Fatalf("expected lower-pressure Computer selection, got %+v", placement)
	}
}

func TestRemoteLoadCommandRequiresSignedCurrentPlacement(t *testing.T) {
	load := Manifest{
		ID:        "44444444-4444-4444-8444-444444444444",
		ServiceID: "remote-api",
		Hosts: map[HostKind]HostTarget{
			HostDesktop: {
				Enabled: true,
				Driver: &Driver{
					Kind:   DriverOCI,
					Image:  "example/remote-api:1",
					Engine: EnginePlacement{Pin: EngineDocker},
				},
			},
		},
	}
	catalog := NewCatalog([]Manifest{load})
	store, err := NewPersistentStore(
		HostDesktop,
		catalog,
		filepath.Join(t.TempDir(), ".xallet", "state.json"),
	)
	if err != nil {
		t.Fatalf("create persistent store: %v", err)
	}
	defer store.ControlPlane().Close()
	if _, err := store.ControlPlane().PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatalf("configure entity: %v", err)
	}
	runtimeInventory := EngineInventory{
		EngineID:     EngineDocker,
		Available:    true,
		Health:       "healthy",
		Capabilities: []string{"image.oci"},
		ObservedAt:   time.Now().UTC(),
	}
	if _, err := store.ControlPlane().PublishLocalRuntimeInventory([]EngineInventory{runtimeInventory}); err != nil {
		t.Fatalf("publish runtime inventory: %v", err)
	}
	placement, err := store.ControlPlane().PlanLoadPlacement(
		load,
		load.Hosts[HostDesktop].Driver,
		LoadPlacementInput{},
	)
	if err != nil {
		t.Fatalf("plan load placement: %v", err)
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	var operationsMu sync.Mutex
	operations := []string{}
	supervisor.SetOCIRuntime(
		NewEngineRegistry(staticEngineProbe{inventory: runtimeInventory}),
		NewContainerEngineRegistry(&fakeContainerEngine{
			id:  EngineDocker,
			mu:  &operationsMu,
			ops: &operations,
		}),
	)
	server := NewServer(HostDesktop, catalog, store, supervisor)
	if err := server.RequireAdminToken("admin-secret"); err != nil {
		t.Fatalf("require admin token: %v", err)
	}
	store.ControlPlane().client = &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		response := httptest.NewRecorder()
		server.Routes().ServeHTTP(response, request)
		return response.Result(), nil
	})}
	server.SetControlAdvertiseURL("http://127.0.0.1:19090")
	if err := server.publishRemoteLoadEndpoint(store.ControlPlane(), placement.TargetNodeID); err != nil {
		t.Fatalf("publish control endpoints: %v", err)
	}
	endpoints, err := store.ControlPlane().ListEndpoints(placement.TargetNodeID)
	if err != nil {
		t.Fatalf("list advertised control endpoints: %v", err)
	}
	capabilities := map[string]bool{}
	for _, endpoint := range endpoints {
		capabilities[endpoint.Capability] = endpoint.Enabled
	}
	if !capabilities["runtime.load.control"] || !capabilities["sync.control"] || capabilities[peerGatewayCapability] || !capabilities[snapshotHandoffControlCapability] {
		t.Fatalf("plain HTTP control URL must disable peer gateway while keeping local control endpoints available, got %+v", endpoints)
	}
	server.SetControlAdvertiseURL("https://desktop.example")
	if err := server.publishRemoteLoadEndpoint(store.ControlPlane(), placement.TargetNodeID); err != nil {
		t.Fatalf("publish secure control endpoints: %v", err)
	}
	endpoints, err = store.ControlPlane().ListEndpoints(placement.TargetNodeID)
	if err != nil {
		t.Fatalf("list secure advertised control endpoints: %v", err)
	}
	for _, endpoint := range endpoints {
		if endpoint.Capability == peerGatewayCapability && !endpoint.Enabled {
			t.Fatalf("HTTPS control URL must enable peer gateway: %+v", endpoint)
		}
	}
	// A signed command must be usable on first contact, before the ordinary
	// placement replication stream reaches this host.
	if _, err := store.ControlPlane().db.Exec(`DELETE FROM load_placements WHERE load_id=?`, load.ID); err != nil {
		t.Fatalf("remove replicated placement: %v", err)
	}
	identity, err := store.localIdentityForSigning()
	if err != nil {
		t.Fatalf("load signing identity: %v", err)
	}
	privateKey, err := base64.RawStdEncoding.DecodeString(identity.PrivateKey)
	if err != nil {
		t.Fatalf("decode private key: %v", err)
	}
	input := RemoteLoadCommandInput{
		SourceNodeID:      identity.NodeID,
		LoadID:            load.ID,
		PocketID:          placement.PocketID,
		GuestComputerID:   placement.GuestComputerID,
		PlacementRevision: placement.Revision,
		Placement:         &placement,
		DesiredStatus:     StatusRunning,
		IdempotencyKey:    "remote-command-1",
	}
	input.Signature = base64.RawStdEncoding.EncodeToString(
		ed25519.Sign(ed25519.PrivateKey(privateKey), []byte(remoteLoadCommandSigningPayload(input))),
	)
	body, _ := json.Marshal(input)
	request := httptest.NewRequest(http.MethodPost, "/api/loads", bytes.NewReader(body))
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatalf("expected signed remote command status 202, got %d: %s", response.Code, response.Body.String())
	}
	if admitted, err := store.ControlPlane().GetLoadPlacement(load.ID); err != nil || !sameRemoteLoadPlacement(admitted, placement) {
		t.Fatalf("expected command to admit its signed placement, got %+v (%v)", admitted, err)
	}

	request = httptest.NewRequest(http.MethodPost, "/api/loads", bytes.NewReader(body))
	response = httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("expected idempotent replay status 200, got %d: %s", response.Code, response.Body.String())
	}

	wrongGuest := input
	wrongGuest.GuestComputerID = "computer:guest/other-vm"
	wrongGuest.IdempotencyKey = "remote-command-wrong-guest"
	wrongGuest.Signature = base64.RawStdEncoding.EncodeToString(
		ed25519.Sign(ed25519.PrivateKey(privateKey), []byte(remoteLoadCommandSigningPayload(wrongGuest))),
	)
	body, _ = json.Marshal(wrongGuest)
	request = httptest.NewRequest(http.MethodPost, "/api/loads", bytes.NewReader(body))
	response = httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("expected wrong guest Computer command status 400, got %d: %s", response.Code, response.Body.String())
	}

	input.Signature = "invalid"
	body, _ = json.Marshal(input)
	request = httptest.NewRequest(http.MethodPost, "/api/loads", bytes.NewReader(body))
	response = httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("expected unsigned idempotent replay status 400, got %d: %s", response.Code, response.Body.String())
	}

	input.IdempotencyKey = "remote-command-invalid"
	body, _ = json.Marshal(input)
	request = httptest.NewRequest(http.MethodPost, "/api/loads", bytes.NewReader(body))
	response = httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("expected invalid signature status 400, got %d: %s", response.Code, response.Body.String())
	}

	dispatchBody := bytes.NewReader([]byte(`{"desiredStatus":"running"}`))
	request = httptest.NewRequest(
		http.MethodPost,
		"/api/loads/"+load.ID+"/desired",
		dispatchBody,
	)
	request.Header.Set("Authorization", "Bearer admin-secret")
	response = httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatalf("expected remote dispatch status 202, got %d: %s", response.Code, response.Body.String())
	}
	var dispatched RemoteLoadCommandRecord
	if err := json.NewDecoder(response.Body).Decode(&dispatched); err != nil {
		t.Fatalf("decode dispatched command: %v", err)
	}
	if dispatched.TargetNodeID != placement.TargetNodeID || dispatched.Status != "desired-recorded" {
		t.Fatalf("unexpected dispatched command: %+v", dispatched)
	}
	if dispatched.LoadID != placement.LoadID || dispatched.PocketID != placement.PocketID || dispatched.GuestComputerID != placement.GuestComputerID {
		t.Fatalf("expected canonical remote command identity: %+v", dispatched)
	}
	state, ok := store.Get(load.ID)
	if !ok || state.DesiredStatus != StatusRunning {
		t.Fatalf("expected remote command to enter desired-state reconciliation, got %+v", state)
	}
	supervisor.ReconcileOnce(context.Background(), catalog)
	supervisor.ReconcileOnce(context.Background(), catalog)
	state, ok = store.Get(load.ID)
	if !ok || state.Status != StatusRunning {
		t.Fatalf("expected normal OCI reconciliation to start remote load, got %+v", state)
	}
	operationsMu.Lock()
	operationCount := len(operations)
	operationsMu.Unlock()
	if operationCount == 0 {
		t.Fatal("expected remote desired state to reach the selected OCI engine")
	}
	observations, err := store.ControlPlane().ListLoadObservations(load.ID)
	if err != nil {
		t.Fatalf("list load observations: %v", err)
	}
	if len(observations) != 1 || observations[0].Status != StatusRunning ||
		observations[0].PlacementRevision != placement.Revision {
		t.Fatalf("expected replicated running observation, got %+v", observations)
	}
}

func TestPersistentStoreRestoresPlacedRuntimeManifest(t *testing.T) {
	definition := Manifest{
		ServiceID: "placed-api",
		Name:      "Placed API",
		Hosts: map[HostKind]HostTarget{
			HostDesktop: {
				Enabled: true,
				Driver: &Driver{
					Kind:   DriverOCI,
					Image:  "example/placed-api:1",
					Engine: EnginePlacement{Prefer: []EngineID{EnginePodman, EngineDocker}},
				},
			},
		},
	}
	firstCatalog := NewCatalog([]Manifest{definition})
	statePath := filepath.Join(t.TempDir(), ".xallet", "state.json")
	store, err := NewPersistentStore(HostDesktop, firstCatalog, statePath)
	if err != nil {
		t.Fatalf("create persistent store: %v", err)
	}
	placed := definition
	placed.ID = "55555555-5555-4555-8555-555555555555"
	target := placed.Hosts[HostDesktop]
	driver := *target.Driver
	driver.Engine = cloneEnginePlacement(driver.Engine)
	driver.Engine.Pin = EngineDocker
	driver.Engine.Prefer = nil
	target.Driver = &driver
	placed.Hosts = map[HostKind]HostTarget{HostDesktop: target}
	if _, err := store.RegisterRuntimeManifest(placed); err != nil {
		t.Fatalf("register placed runtime manifest: %v", err)
	}
	store.SetDesiredStatus(placed.ID, StatusRunning)
	if err := store.ControlPlane().Close(); err != nil {
		t.Fatalf("close first control plane: %v", err)
	}

	freshCatalog := NewCatalog([]Manifest{definition})
	restarted, err := NewPersistentStore(HostDesktop, freshCatalog, statePath)
	if err != nil {
		t.Fatalf("restore persistent store: %v", err)
	}
	defer restarted.ControlPlane().Close()
	restored, ok := restarted.GetRuntimeManifest(placed.ID)
	if !ok || restored.ServiceID != definition.ServiceID {
		t.Fatalf("expected restored placed runtime manifest, got %+v", restored)
	}
	restoredDriver := restored.Hosts[HostDesktop].Driver
	if restoredDriver == nil || restoredDriver.Engine.Pin != EngineDocker || len(restoredDriver.Engine.Prefer) != 0 {
		t.Fatalf("expected restored engine pin, got %+v", restoredDriver)
	}
	state, ok := restarted.Get(placed.ID)
	if !ok || state.DesiredStatus != StatusRunning {
		t.Fatalf("expected restored placed load desired state, got %+v", state)
	}
}
