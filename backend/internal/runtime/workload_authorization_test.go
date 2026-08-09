package runtime

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestOffDeviceWorkloadActionRequiresGrantAndApproval(t *testing.T) {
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
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatalf("load local identity: %v", err)
	}
	if _, err := store.UpsertNode(NodeRecordInput{
		NodeID: identity.NodeID, EntityID: "entity-main",
		Roles:     []NodeRole{NodeRoleHost, NodeRoleSync},
		Placement: NodePlacementDevice, Platform: "desktop",
		PublicKey: identity.PublicKey, TrustLevel: NodeTrustTrusted,
	}); err != nil {
		t.Fatalf("register local node: %v", err)
	}
	if _, err := store.UpsertNode(NodeRecordInput{
		NodeID: "remote-host", EntityID: "entity-main",
		Roles:     []NodeRole{NodeRoleHost, NodeRoleSync},
		Placement: NodePlacementRemote, Platform: "linux",
		TrustLevel: NodeTrustPaired,
	}); err != nil {
		t.Fatalf("register remote node: %v", err)
	}
	workload := Manifest{
		ID:        "66666666-6666-4666-8666-666666666666",
		ServiceID: "remote-service",
	}
	placement := WorkloadPlacement{
		WorkloadID: workload.ID, ServiceID: workload.ServiceID,
		LoadID: "load-remote", PocketID: "pocket-remote",
		EntityID: "entity-main", TargetNodeID: "remote-host",
		EngineID: EngineDocker, Revision: 3,
		Status:    WorkloadPlacementPlanned,
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	if _, _, err := control.AuthorizeWorkloadAction(workload, placement, "start", "", ""); err == nil {
		t.Fatal("expected off-device action without grant to fail")
	}
	grant, err := control.UpsertWorkloadGrant(WorkloadGrantInput{
		Name: "Start remote service", ServiceID: workload.ServiceID,
		PocketID:     placement.PocketID,
		TargetNodeID: placement.TargetNodeID, Actions: []string{"start", "stop"},
		Approval: ApprovalEveryTime,
	})
	if err != nil {
		t.Fatalf("create workload grant: %v", err)
	}
	approval, authorized, err := control.AuthorizeWorkloadAction(
		workload, placement, "start", grant.ID, "",
	)
	if err != nil {
		t.Fatalf("request workload approval: %v", err)
	}
	if approval.LoadID != placement.LoadID || approval.PocketID != placement.PocketID {
		t.Fatalf("expected canonical approval identity, got %+v", approval)
	}
	if authorized || approval.Status != WorkloadApprovalPending {
		t.Fatalf("expected pending approval, got authorized=%v approval=%+v", authorized, approval)
	}
	approved, err := control.DecideWorkloadApproval(approval.ID, true)
	if err != nil {
		t.Fatalf("approve workload action: %v", err)
	}
	if approved.Status != WorkloadApprovalApproved {
		t.Fatalf("expected approved workload action, got %+v", approved)
	}
	reused, authorized, err := control.AuthorizeWorkloadAction(
		workload, placement, "start", "", approval.ID,
	)
	if err != nil || !authorized || reused.ID != approval.ID {
		t.Fatalf("reuse approved action: value=%+v authorized=%v err=%v", reused, authorized, err)
	}
	if _, _, err := control.AuthorizeWorkloadAction(
		workload, placement, "stop", "", approval.ID,
	); err == nil {
		t.Fatal("expected approval to be bound to one action")
	}
}

func TestAutomaticWorkloadGrantAuthorizesMatchingPlacement(t *testing.T) {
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
	})
	_, _ = store.UpsertNode(NodeRecordInput{
		NodeID: "cloud", EntityID: "entity-1",
		Roles:     []NodeRole{NodeRoleHost, NodeRoleSync},
		Placement: NodePlacementRemote, Platform: "cloud",
		TrustLevel: NodeTrustTrusted,
	})
	grant, err := control.UpsertWorkloadGrant(WorkloadGrantInput{
		Name: "Automatic stop", ServiceID: "service-a",
		Actions: []string{"stop"}, Approval: ApprovalAutomatic,
	})
	if err != nil {
		t.Fatal(err)
	}
	workload := Manifest{ID: "77777777-7777-4777-8777-777777777777", ServiceID: "service-a"}
	placement := WorkloadPlacement{
		WorkloadID: workload.ID, ServiceID: workload.ServiceID,
		EntityID: "entity-1", TargetNodeID: "cloud",
		EngineID: EngineDocker, Revision: 1,
	}
	approval, authorized, err := control.AuthorizeWorkloadAction(workload, placement, "stop", grant.ID, "")
	if err != nil || !authorized || approval.Status != WorkloadApprovalApproved {
		t.Fatalf("automatic workload grant: approval=%+v authorized=%v err=%v", approval, authorized, err)
	}
}

func TestRemoteWorkloadLogsRequireSignedApprovedSingleUseRequest(t *testing.T) {
	workload := Manifest{
		ID:        "88888888-8888-4888-8888-888888888888",
		ServiceID: "remote-logs",
		Hosts: map[HostKind]HostTarget{
			HostDesktop: {
				Enabled: true,
				Driver: &Driver{
					Kind: DriverOCI, Image: "example/logs:1",
					Engine: EnginePlacement{Pin: EngineDocker},
				},
			},
		},
	}
	catalog := NewCatalog([]Manifest{workload})
	store, err := NewPersistentStore(
		HostDesktop, catalog,
		filepath.Join(t.TempDir(), ".xallet", "state.json"),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	sourcePublic, sourcePrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	identity, _ := store.LocalIdentity()
	_, _ = store.UpsertNode(NodeRecordInput{
		NodeID: identity.NodeID, EntityID: "entity-main",
		Roles:     []NodeRole{NodeRoleHost, NodeRoleSync},
		Placement: NodePlacementRemote, Platform: "linux",
		PublicKey: identity.PublicKey, TrustLevel: NodeTrustTrusted,
	})
	_, _ = store.UpsertNode(NodeRecordInput{
		NodeID: "coordinator", EntityID: "entity-main",
		Roles:     []NodeRole{NodeRoleHost, NodeRoleSync},
		Placement: NodePlacementDevice, Platform: "desktop",
		PublicKey:  base64.RawStdEncoding.EncodeToString(sourcePublic),
		TrustLevel: NodeTrustTrusted,
	})
	if _, err := control.PutEntity(EntityInput{
		ID: "entity-main", DisplayName: "Main", CoordinatorNodeID: "coordinator",
	}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	placement := WorkloadPlacement{
		WorkloadID: workload.ID, ServiceID: workload.ServiceID,
		EntityID: "entity-main", TargetNodeID: identity.NodeID,
		EngineID: EngineDocker, Revision: 4,
		Status: WorkloadPlacementPlanned, CreatedAt: now, UpdatedAt: now,
	}
	if err := control.applyWorkloadPlacement(placement); err != nil {
		t.Fatal(err)
	}
	approval := WorkloadApproval{
		ID: "wapproval-logs", EntityID: "entity-main", GrantID: "wgrant-logs",
		WorkloadID: workload.ID, ServiceID: workload.ServiceID,
		TargetNodeID: identity.NodeID, PlacementRevision: placement.Revision,
		Action: "logs", Status: WorkloadApprovalApproved,
		RequestedByNodeID: "coordinator", ApprovedByNodeID: "coordinator",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := control.applyWorkloadApproval(approval); err != nil {
		t.Fatal(err)
	}
	store.AppendLog(workload.ID, "remote log line")
	server := NewServer(
		HostDesktop, catalog, store,
		NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{}),
	)
	input := RemoteWorkloadLogInput{
		SourceNodeID: "coordinator", WorkloadID: workload.ID,
		PlacementRevision: placement.Revision, ApprovalID: approval.ID,
		Tail: 50, Nonce: "single-use-log-request",
	}
	input.Signature = base64.RawStdEncoding.EncodeToString(
		ed25519.Sign(sourcePrivate, []byte(remoteWorkloadLogSigningPayload(input))),
	)
	payload, _ := json.Marshal(input)
	request := httptest.NewRequest(http.MethodPost, "/api/loads/"+workload.ID+"/logs?source=remote", bytes.NewReader(payload))
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("expected authorized remote logs, got %d: %s", response.Code, response.Body.String())
	}
	var result RemoteWorkloadLogResult
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if len(result.Logs) == 0 || result.Logs[0] != "remote log line" {
		t.Fatalf("unexpected remote logs: %+v", result)
	}
	request = httptest.NewRequest(http.MethodPost, "/api/loads/"+workload.ID+"/logs?source=remote", bytes.NewReader(payload))
	response = httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusConflict {
		t.Fatalf("expected nonce replay rejection, got %d: %s", response.Code, response.Body.String())
	}
}
