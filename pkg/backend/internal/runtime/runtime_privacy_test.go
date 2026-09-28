package runtime

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestComputerGraphDoesNotExposeHostPrivateWorkerDetails(t *testing.T) {
	store, control := newRoutingTestStore(t)
	entity, err := control.PutEntity(EntityInput{ID: "entity-privacy", DisplayName: "Privacy"})
	if err != nil {
		t.Fatal(err)
	}
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpsertNode(NodeRecordInput{
		NodeID: identity.NodeID, EntityID: entity.ID, NodeKind: NodeKindHost,
		PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "test",
		TrustLevel: NodeTrustTrusted, PublicKey: identity.PublicKey,
	}); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	workerPackageID := "package:worker/private"
	input := HostRuntimeInventory{
		NodeID: identity.NodeID, EntityID: entity.ID, ObservedAt: now,
		Engines: []EngineInventory{{EngineID: EngineDocker, Available: false, Health: "unavailable", Error: "provider-native response with /private/path"}},
		Packages: []HostRuntimePackage{{
			ID: workerPackageID, Name: "Private Worker", Roles: []PackageRole{PackageRoleWorker},
			ObservedAt: now,
		}},
		Workers: []HostRuntimeWorker{{
			ID: "worker:private", PackageID: workerPackageID, Status: "running",
			Ownership: "managed", PID: 4242, ObservedAt: now,
		}},
	}
	control.syncComputerInventory(&input)
	if input.Workers[0].PID != 4242 || input.Computer.Workers[0].PID != 0 {
		t.Fatalf("Computer projection did not separate host-private PID: %+v", input)
	}
	if err := control.applyHostRuntimeInventory(input); err != nil {
		t.Fatal(err)
	}

	inventory, err := control.GetHostRuntimeInventory(identity.NodeID)
	if err != nil {
		t.Fatal(err)
	}
	if len(inventory.Workers) != 1 || inventory.Workers[0].PID != 0 {
		t.Fatalf("persisted inventory should not retain a supervision PID: %+v", inventory.Workers)
	}
	if len(inventory.Computer.Workers) != 1 || inventory.Computer.Workers[0].PID != 0 {
		t.Fatalf("Computer graph retained host-private PID: %+v", inventory.Computer.Workers)
	}
	if len(inventory.Computer.Engines) != 1 || inventory.Computer.Engines[0].Error != "" {
		t.Fatalf("Computer graph retained provider-native engine error: %+v", inventory.Computer.Engines)
	}

	server := newLegacyInterfaceTestServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(t.TempDir(), HostDesktop, store, nil))
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/nodes/"+identity.NodeID, nil))
	if response.Code != http.StatusOK {
		t.Fatalf("node detail: %d %s", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), "4242") || strings.Contains(response.Body.String(), "/private/path") || strings.Contains(response.Body.String(), `"pid"`) {
		t.Fatalf("node graph leaked host-private worker details: %s", response.Body.String())
	}
	var detail NodeTopologyDetail
	if err := json.Unmarshal(response.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Computer == nil || len(detail.Computer.Workers) != 1 || detail.Computer.Workers[0].PID != 0 {
		t.Fatalf("node graph did not return the sanitized Computer projection: %+v", detail.Computer)
	}
}
