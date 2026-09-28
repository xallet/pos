package runtime

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/xallet/xallet/protocol/nodecontrol"
)

func TestNodeControlRPCServesSignedRemoteLoadLogs(t *testing.T) {
	load := Manifest{
		ID: "91919191-9191-4919-8919-919191919191", ServiceID: "node-control-logs",
		Hosts: map[HostKind]HostTarget{
			HostDesktop: {
				Enabled: true,
				Driver:  &Driver{Kind: DriverOCI, Image: "example/logs:1", Engine: EnginePlacement{Pin: EngineDocker}},
			},
		},
	}
	storeA, controlA := newRoutingTestStore(t)
	storeB, controlB := newRoutingTestStore(t)
	identityA, err := storeA.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	identityB, err := storeB.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	nodeA := NodeRecordInput{
		NodeID: identityA.NodeID, EntityID: "entity-node-control", NodeKind: NodeKindHost, PeerRole: PeerRoleMain,
		Placement: NodePlacementDevice, Platform: "desktop", PublicKey: identityA.PublicKey, RPCCertificate: identityA.RPCCertificate,
		TrustLevel: NodeTrustTrusted,
	}
	nodeB := NodeRecordInput{
		NodeID: identityB.NodeID, EntityID: "entity-node-control", NodeKind: NodeKindHost, PeerRole: PeerRoleMain,
		Placement: NodePlacementRemote, Platform: "linux", PublicKey: identityB.PublicKey, RPCCertificate: identityB.RPCCertificate,
		TrustLevel: NodeTrustTrusted,
	}
	for _, value := range []struct {
		store *Store
		nodes []NodeRecordInput
	}{
		{store: storeA, nodes: []NodeRecordInput{nodeA, nodeB}},
		{store: storeB, nodes: []NodeRecordInput{nodeB, nodeA}},
	} {
		for _, node := range value.nodes {
			if _, err := value.store.UpsertNode(node); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, control := range []*ControlPlane{controlA, controlB} {
		if _, err := control.PutEntity(EntityInput{ID: "entity-node-control", DisplayName: "Node control", CoordinatorNodeID: identityA.NodeID}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := storeB.RegisterRuntimeManifest(load); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	placement := LoadPlacement{
		LoadID: load.ID, ServiceID: load.ServiceID, EntityID: "entity-node-control", TargetNodeID: identityB.NodeID,
		EngineID: EngineDocker, Revision: 1, Status: LoadPlacementPlanned, CreatedAt: now, UpdatedAt: now,
	}
	if err := controlB.applyLoadPlacement(placement); err != nil {
		t.Fatal(err)
	}
	approval := LoadApproval{
		ID: "approval-node-control-logs", EntityID: "entity-node-control", GrantID: "grant-node-control-logs",
		LoadID: load.ID, ServiceID: load.ServiceID, TargetNodeID: identityB.NodeID, PlacementRevision: placement.Revision,
		Action: "logs", Status: LoadApprovalApproved, RequestedByNodeID: identityA.NodeID, ApprovedByNodeID: identityA.NodeID,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := controlB.applyLoadApproval(approval); err != nil {
		t.Fatal(err)
	}
	storeB.AppendLog(load.ID, "Node-control RPC log line")

	serverB := NewServer(HostDesktop, NewCatalog([]Manifest{load}), storeB, NewSupervisor(t.TempDir(), HostDesktop, storeB, &fakeRunner{}))
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	rpcServer, err := serverB.NewNodeControlRPCServer(listener)
	if err != nil {
		_ = listener.Close()
		t.Fatal(err)
	}
	serveDone := make(chan error, 1)
	go func() { serveDone <- rpcServer.Serve(context.Background()) }()
	defer func() {
		_ = rpcServer.Close()
		if serveErr := <-serveDone; serveErr != nil {
			t.Errorf("serve Node-control RPC: %v", serveErr)
		}
	}()
	address, ok := rpcServer.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatal("Node-control RPC did not expose a TCP address")
	}
	rpcURL, err := NodeControlAdvertiseURL("127.0.0.1", address.Port)
	if err != nil {
		t.Fatal(err)
	}
	enabled := true
	if _, err := controlA.UpsertEndpoint(identityB.NodeID, NodeEndpointInput{Capability: nodeControlEndpointCapability, URL: rpcURL, Enabled: &enabled}); err != nil {
		t.Fatal(err)
	}

	signingIdentity, err := storeA.localIdentityForSigning()
	if err != nil {
		t.Fatal(err)
	}
	privateKey, err := base64.RawStdEncoding.DecodeString(signingIdentity.PrivateKey)
	if err != nil || len(privateKey) != ed25519.PrivateKeySize {
		t.Fatal("source Node signing key is unavailable")
	}
	input := RemoteLoadLogInput{
		SourceNodeID: identityA.NodeID, LoadID: load.ID, PlacementRevision: placement.Revision,
		ApprovalID: approval.ID, Tail: 20, Nonce: "node-control-log-read",
	}
	input.Signature = base64.RawStdEncoding.EncodeToString(
		ed25519.Sign(ed25519.PrivateKey(privateKey), []byte(remoteLoadLogSigningPayload(input))),
	)
	serverA := NewServer(HostDesktop, NewCatalog(nil), storeA, NewSupervisor(t.TempDir(), HostDesktop, storeA, &fakeRunner{}))
	var result RemoteLoadLogResult
	used, err := serverA.callNodeControl(context.Background(), controlA, identityB.NodeID, nodecontrol.OperationLoadLogs, "node-control-log-read", input, &result)
	if err != nil || !used {
		t.Fatalf("call Node-control logs: used=%t result=%+v err=%v", used, result, err)
	}
	if result.NodeID != identityB.NodeID || len(result.Logs) != 1 || result.Logs[0] != "Node-control RPC log line" {
		t.Fatalf("unexpected Node-control log result: %+v", result)
	}
}

func TestDecodeNodeControlPayloadRejectsTrailingJSON(t *testing.T) {
	var payload struct {
		LoadID string `json:"loadId"`
	}
	if err := decodeNodeControlPayload([]byte(`{"loadId":"load-1"}{"loadId":"load-2"}`), &payload); err == nil {
		t.Fatal("Node-control payload with a second JSON value must be rejected")
	}
	if err := decodeNodeControlPayload([]byte(`{"loadId":"load-1","unexpected":true}`), &payload); err == nil {
		t.Fatal("Node-control payload with an unknown field must be rejected")
	}
}

func TestNodeControlRPCExecutesSignedRemoteLoadCommand(t *testing.T) {
	load := Manifest{
		ID: "92929292-9292-4929-8929-929292929292", ServiceID: "node-control-exec",
		Hosts: map[HostKind]HostTarget{
			HostDesktop: {
				Enabled: true,
				Driver:  &Driver{Kind: DriverOCI, Image: "example/exec:1", Engine: EnginePlacement{Pin: EngineDocker}},
			},
		},
	}
	storeA, controlA := newRoutingTestStore(t)
	storeB, controlB := newRoutingTestStore(t)
	identityA, err := storeA.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	identityB, err := storeB.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	nodeA := NodeRecordInput{
		NodeID: identityA.NodeID, EntityID: "entity-node-control-exec", NodeKind: NodeKindHost, PeerRole: PeerRoleMain,
		Placement: NodePlacementDevice, Platform: "desktop", PublicKey: identityA.PublicKey, RPCCertificate: identityA.RPCCertificate,
		TrustLevel: NodeTrustTrusted,
	}
	nodeB := NodeRecordInput{
		NodeID: identityB.NodeID, EntityID: "entity-node-control-exec", NodeKind: NodeKindHost, PeerRole: PeerRoleMain,
		Placement: NodePlacementRemote, Platform: "linux", PublicKey: identityB.PublicKey, RPCCertificate: identityB.RPCCertificate,
		TrustLevel: NodeTrustTrusted,
	}
	for _, value := range []struct {
		store *Store
		nodes []NodeRecordInput
	}{
		{store: storeA, nodes: []NodeRecordInput{nodeA, nodeB}},
		{store: storeB, nodes: []NodeRecordInput{nodeB, nodeA}},
	} {
		for _, node := range value.nodes {
			if _, err := value.store.UpsertNode(node); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, control := range []*ControlPlane{controlA, controlB} {
		if _, err := control.PutEntity(EntityInput{
			ID: "entity-node-control-exec", DisplayName: "Node control exec", CoordinatorNodeID: identityA.NodeID,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := storeB.RegisterRuntimeManifest(load); err != nil {
		t.Fatal(err)
	}
	if _, err := storeB.SavePocket(
		PocketSpec{Name: load.ID, Items: map[string]PocketItem{"main": {Image: load.Hosts[HostDesktop].Driver.Image}}},
		PocketPlan{PocketID: load.ID, Name: load.ID, Items: []PlannedItem{{ItemID: "main", PocketID: load.ID, Replicas: 1, EngineID: EngineDocker}}},
	); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if _, err := storeB.SetPocketRuntime(load.ID, PocketRunning, []Load{{
		LoadID: "inner-load", ID: "inner-id", PocketID: load.ID, ServiceID: "main", Replica: 1,
		EngineID: EngineDocker, EngineNativeID: "native", Status: LoadRunning, CreatedAt: now, UpdatedAt: now,
	}}, ""); err != nil {
		t.Fatal(err)
	}
	placement := LoadPlacement{
		LoadID: load.ID, PocketID: load.ID, ServiceID: load.ServiceID, EntityID: "entity-node-control-exec",
		TargetNodeID: identityB.NodeID, EngineID: EngineDocker, Revision: 1, Status: LoadPlacementPlanned,
		CreatedAt: now, UpdatedAt: now,
	}
	for _, control := range []*ControlPlane{controlA, controlB} {
		if err := control.applyLoadPlacement(placement); err != nil {
			t.Fatal(err)
		}
	}
	approval := LoadApproval{
		ID: "approval-node-control-exec", EntityID: "entity-node-control-exec", GrantID: "grant-node-control-exec",
		LoadID: load.ID, PocketID: load.ID, ServiceID: load.ServiceID, TargetNodeID: identityB.NodeID,
		PlacementRevision: placement.Revision, Action: "exec", Status: LoadApprovalApproved,
		RequestedByNodeID: identityA.NodeID, ApprovedByNodeID: identityA.NodeID, CreatedAt: now, UpdatedAt: now,
	}
	if err := controlB.applyLoadApproval(approval); err != nil {
		t.Fatal(err)
	}
	operations := []string{}
	var operationsMu sync.Mutex
	engine := &remoteExecTestEngine{
		fakeContainerEngine: &fakeContainerEngine{id: EngineDocker, mu: &operationsMu, ops: &operations},
		output:              "Node-control RPC command output",
	}
	supervisorB := NewSupervisor(t.TempDir(), HostDesktop, storeB, &fakeRunner{})
	supervisorB.SetOCIRuntime(nil, NewContainerEngineRegistry(engine))
	serverB := NewServer(HostDesktop, NewCatalog([]Manifest{load}), storeB, supervisorB)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	rpcServer, err := serverB.NewNodeControlRPCServer(listener)
	if err != nil {
		_ = listener.Close()
		t.Fatal(err)
	}
	serveDone := make(chan error, 1)
	go func() { serveDone <- rpcServer.Serve(context.Background()) }()
	defer func() {
		_ = rpcServer.Close()
		if serveErr := <-serveDone; serveErr != nil {
			t.Errorf("serve Node-control RPC: %v", serveErr)
		}
	}()
	address, ok := rpcServer.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatal("Node-control RPC did not expose a TCP address")
	}
	rpcURL, err := NodeControlAdvertiseURL("127.0.0.1", address.Port)
	if err != nil {
		t.Fatal(err)
	}
	enabled := true
	if _, err := controlA.UpsertEndpoint(identityB.NodeID, NodeEndpointInput{
		Capability: nodeControlEndpointCapability, URL: rpcURL, Enabled: &enabled,
	}); err != nil {
		t.Fatal(err)
	}

	serverA := NewServer(HostDesktop, NewCatalog(nil), storeA, NewSupervisor(t.TempDir(), HostDesktop, storeA, &fakeRunner{}))
	result, err := serverA.dispatchRemoteLoadExec(
		context.Background(), controlA, placement, approval, 1, []string{"python", "--version"},
	)
	if err != nil {
		t.Fatalf("dispatch remote Load execution through Node-control RPC: %v", err)
	}
	if result.NodeID != identityB.NodeID || result.Output != "Node-control RPC command output" || result.Replica != 1 {
		t.Fatalf("unexpected Node-control RPC execution result: %+v", result)
	}
	operationsMu.Lock()
	defer operationsMu.Unlock()
	if len(operations) != 1 || operations[0] != "docker exec python --version" {
		t.Fatalf("expected one target-only execution over Node-control RPC, got %v", operations)
	}
}
