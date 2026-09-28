package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	packagekernel "github.com/xallet/xallet/kernel"
	packageprotocol "github.com/xallet/xallet/protocol"
	pluginprotocol "github.com/xallet/xallet/protocol/plugin"
)

type handoffWorkerPackage struct {
	mu          sync.Mutex
	invocations []PluginInvocation
}

func (p *handoffWorkerPackage) ID() string { return "xallet.io/script-runner" }

func (p *handoffWorkerPackage) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: p.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []string{"worker"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindWorker},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation, pluginprotocol.SurfaceAction},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityObserve, pluginprotocol.CapabilityRemove, pluginprotocol.OperationCheckpointExport, pluginprotocol.OperationCheckpointImport},
	}
}

func (p *handoffWorkerPackage) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{Status: "running"}, nil
}

func (p *handoffWorkerPackage) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{Status: "stopped"}, nil
}

func (p *handoffWorkerPackage) Invoke(_ context.Context, invocation PluginInvocation) (pluginprotocol.Result, error) {
	p.mu.Lock()
	p.invocations = append(p.invocations, invocation)
	p.mu.Unlock()
	if invocation.Operation == pluginprotocol.OperationRemove {
		return pluginprotocol.Result{Status: "stopped", Message: "Worker stopped"}, nil
	}
	if invocation.Operation == pluginprotocol.OperationCheckpointExport {
		checkpoint, err := packageprotocol.NewWorkerCheckpoint(invocation.WorkerID, invocation.PackageID, "1", json.RawMessage(`{"cursor":4,"source":"worker"}`))
		if err != nil {
			return pluginprotocol.Result{}, err
		}
		return pluginprotocol.Result{Status: "ready", Checkpoint: &checkpoint}, nil
	}
	if invocation.Operation == pluginprotocol.OperationCheckpointImport {
		if invocation.Checkpoint == nil || invocation.Checkpoint.WorkerID != invocation.WorkerID {
			return pluginprotocol.Result{}, errors.New("checkpoint was not imported with the Worker identity")
		}
		return pluginprotocol.Result{Status: "ready", Message: "Worker checkpoint imported"}, nil
	}
	return pluginprotocol.Result{Status: "running", Message: "Worker running"}, nil
}

func TestWorkerHandoffUsesSignedPrepareStopActivateFlow(t *testing.T) {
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
	nodeA := NodeRecordInput{NodeID: identityA.NodeID, EntityID: "entity-handoff", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", TrustLevel: NodeTrustTrusted, PublicKey: identityA.PublicKey, RPCCertificate: identityA.RPCCertificate}
	nodeB := NodeRecordInput{NodeID: identityB.NodeID, EntityID: "entity-handoff", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", TrustLevel: NodeTrustPaired, PublicKey: identityB.PublicKey, RPCCertificate: identityB.RPCCertificate}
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
	for _, control := range []*ControlPlane{controlA, controlB} {
		if _, err := control.PutEntity(EntityInput{ID: "entity-handoff", DisplayName: "Handoff", CoordinatorNodeID: identityA.NodeID}); err != nil {
			t.Fatal(err)
		}
	}
	pocket, err := storeA.UpsertPocket(PocketInput{
		ID: "68686868-6868-4686-8686-686868686868",
		Items: []PocketItemInput{{
			ID: "worker", Kind: PocketItemWorker,
			Plugin:        &PluginReference{Source: "xallet.io/script-runner", Version: "^0.1.0"},
			Configuration: map[string]any{"command": "node"}, Approval: "local-approval",
			DesiredStatus: string(StatusRunning),
		}},
	})
	if err != nil {
		t.Fatalf("create Worker Pocket: %v", err)
	}
	load, found := storeA.GetRuntimeManifest(pocket.Items[0].LoadIDs[0])
	if !found {
		t.Fatal("source Worker Load was not materialized")
	}
	workerA := &handoffWorkerPackage{}
	workerB := &handoffWorkerPackage{}
	supervisorA := NewSupervisor(t.TempDir(), HostDesktop, storeA, &fakeRunner{})
	supervisorB := NewSupervisor(t.TempDir(), HostDesktop, storeB, &fakeRunner{})
	supervisorA.SetPlugin(workerA)
	supervisorB.SetPlugin(workerB)
	if state, err := supervisorA.Start(context.Background(), load); err != nil || state.Status != StatusRunning {
		t.Fatalf("start source Worker: state=%+v err=%v", state, err)
	}
	grant, err := controlA.UpsertLoadGrant(LoadGrantInput{
		Name: "Worker handoff", LoadID: load.ID, TargetNodeID: identityB.NodeID,
		Actions: []string{"handoff"}, Approval: ApprovalAutomatic,
	})
	if err != nil {
		t.Fatalf("create handoff grant: %v", err)
	}
	serverB := NewServer(HostDesktop, NewCatalog(nil), storeB, supervisorB)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen for Node-control RPC: %v", err)
	}
	nodeControlServer, err := serverB.NewNodeControlRPCServer(listener)
	if err != nil {
		_ = listener.Close()
		t.Fatalf("create Node-control RPC server: %v", err)
	}
	serveDone := make(chan error, 1)
	go func() { serveDone <- nodeControlServer.Serve(context.Background()) }()
	defer func() {
		_ = nodeControlServer.Close()
		if serveErr := <-serveDone; serveErr != nil {
			t.Errorf("serve Node-control RPC: %v", serveErr)
		}
	}()
	rpcAddress, ok := nodeControlServer.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatal("Node-control RPC did not expose a TCP address")
	}
	rpcURL, err := NodeControlAdvertiseURL("127.0.0.1", rpcAddress.Port)
	if err != nil {
		t.Fatalf("build Node-control RPC endpoint: %v", err)
	}
	enabled := true
	if _, err := controlA.UpsertEndpoint(identityB.NodeID, NodeEndpointInput{
		Capability: nodeControlEndpointCapability, URL: rpcURL, Enabled: &enabled,
	}); err != nil {
		t.Fatal(err)
	}
	serverA := NewServer(HostDesktop, NewCatalog(nil), storeA, supervisorA)
	record, approval, authorized, err := serverA.dispatchWorkerHandoff(context.Background(), controlA, load, workerHandoffStartInput{
		TargetNodeID: identityB.NodeID, Mode: packageprotocol.WorkerHandoffRestart, GrantID: grant.ID,
	})
	if err != nil || !authorized || approval.Status != LoadApprovalApproved || record.Stage != packageprotocol.WorkerHandoffCommitted {
		t.Fatalf("execute Worker handoff: record=%+v approval=%+v authorized=%t err=%v", record, approval, authorized, err)
	}
	sourceState, _ := storeA.Get(load.ID)
	if sourceState.Status != StatusStopped || sourceState.DesiredStatus != StatusStopped {
		t.Fatalf("source Worker was not stopped after commit: %+v", sourceState)
	}
	targetState, found := storeB.Get(record.TargetLoadID)
	if !found || targetState.Status != StatusRunning || targetState.DesiredStatus != StatusRunning {
		t.Fatalf("target Worker was not running after commit: %+v found=%t", targetState, found)
	}
	if len(workerA.invocations) != 2 || len(workerB.invocations) != 1 {
		t.Fatalf("expected source apply/remove and target apply invocations: source=%d target=%d", len(workerA.invocations), len(workerB.invocations))
	}
	if workerB.invocations[0].WorkerID != load.WorkerID || workerB.invocations[0].Authorization == nil ||
		workerB.invocations[0].Authorization.Decision != packageprotocol.AuthorizationApproved {
		t.Fatalf("target Worker did not receive stable identity and authorization: %+v", workerB.invocations[0])
	}
	if persisted, err := controlB.GetWorkerHandoff(record.ID); err != nil || persisted.Stage != packageprotocol.WorkerHandoffCommitted {
		t.Fatalf("target handoff record was not durable: record=%+v err=%v", persisted, err)
	}
}

func TestStatefulWorkerHandoffTransfersCheckpoint(t *testing.T) {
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
	nodeA := NodeRecordInput{NodeID: identityA.NodeID, EntityID: "entity-checkpoint", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", TrustLevel: NodeTrustTrusted, PublicKey: identityA.PublicKey}
	nodeB := NodeRecordInput{NodeID: identityB.NodeID, EntityID: "entity-checkpoint", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", TrustLevel: NodeTrustPaired, PublicKey: identityB.PublicKey}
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
	for _, control := range []*ControlPlane{controlA, controlB} {
		if _, err := control.PutEntity(EntityInput{ID: "entity-checkpoint", DisplayName: "Checkpoint", CoordinatorNodeID: identityA.NodeID}); err != nil {
			t.Fatal(err)
		}
	}
	pocket, err := storeA.UpsertPocket(PocketInput{ID: "69696969-6969-4696-9696-696969696969", Items: []PocketItemInput{{
		ID: "worker", Kind: PocketItemWorker, Plugin: &PluginReference{Source: "xallet.io/script-runner", Version: "^0.1.0"},
		Configuration: map[string]any{"command": "node"}, Approval: "local-approval", DesiredStatus: string(StatusRunning),
	}}})
	if err != nil {
		t.Fatal(err)
	}
	load, found := storeA.GetRuntimeManifest(pocket.Items[0].LoadIDs[0])
	if !found {
		t.Fatal("source Worker Load was not materialized")
	}
	workerA, workerB := &handoffWorkerPackage{}, &handoffWorkerPackage{}
	supervisorA := NewSupervisor(t.TempDir(), HostDesktop, storeA, &fakeRunner{})
	supervisorB := NewSupervisor(t.TempDir(), HostDesktop, storeB, &fakeRunner{})
	supervisorB.SetWorkerHandoffPolicy(packagekernel.WorkerHandoffPolicy{AllowRestart: true, AllowCheckpoint: true})
	supervisorA.SetPlugin(workerA)
	supervisorB.SetPlugin(workerB)
	if _, err := supervisorA.Start(context.Background(), load); err != nil {
		t.Fatalf("start source Worker: %v", err)
	}
	grant, err := controlA.UpsertLoadGrant(LoadGrantInput{Name: "Worker checkpoint", LoadID: load.ID, TargetNodeID: identityB.NodeID, Actions: []string{"handoff"}, Approval: ApprovalAutomatic})
	if err != nil {
		t.Fatal(err)
	}
	serverB := NewServer(HostDesktop, NewCatalog(nil), storeB, supervisorB)
	controlA.client.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		response := httptest.NewRecorder()
		serverB.Routes().ServeHTTP(response, request)
		return response.Result(), nil
	})
	enabled := true
	if _, err := controlA.UpsertEndpoint(identityB.NodeID, NodeEndpointInput{Capability: workerHandoffEndpointCapability, URL: "https://checkpoint-target.test/api/worker-handoffs", Enabled: &enabled}); err != nil {
		t.Fatal(err)
	}
	serverA := NewServer(HostDesktop, NewCatalog(nil), storeA, supervisorA)
	record, _, authorized, err := serverA.dispatchWorkerHandoff(context.Background(), controlA, load, workerHandoffStartInput{
		TargetNodeID: identityB.NodeID, Mode: packageprotocol.WorkerHandoffCheckpoint, Stateful: true, GrantID: grant.ID,
	})
	if err != nil || !authorized || record.Stage != packageprotocol.WorkerHandoffCommitted {
		t.Fatalf("execute stateful Worker handoff: record=%+v authorized=%t err=%v", record, authorized, err)
	}
	if len(workerA.invocations) != 3 || len(workerB.invocations) != 2 {
		t.Fatalf("expected source apply/export/remove and target import/apply: source=%d target=%d", len(workerA.invocations), len(workerB.invocations))
	}
	if workerA.invocations[1].Operation != pluginprotocol.OperationCheckpointExport || workerB.invocations[0].Operation != pluginprotocol.OperationCheckpointImport || workerB.invocations[0].Checkpoint == nil {
		t.Fatalf("checkpoint operations were not routed through Worker Package: source=%+v target=%+v", workerA.invocations, workerB.invocations)
	}
	persisted, err := controlB.GetWorkerHandoff(record.ID)
	if err != nil || persisted.Checkpoint == nil || persisted.Checkpoint.Digest == "" || persisted.Stage != packageprotocol.WorkerHandoffCommitted {
		t.Fatalf("checkpoint was not durably reconciled: record=%+v err=%v", persisted, err)
	}
}

func TestV1WorkerHandoffStatusAndEarlyCancel(t *testing.T) {
	store, control := newRoutingTestStore(t)
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	targetNodeID := "target-handoff-node"
	for _, node := range []NodeRecordInput{
		{NodeID: identity.NodeID, EntityID: "entity-handoff-api", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", TrustLevel: NodeTrustTrusted, PublicKey: identity.PublicKey},
		{NodeID: targetNodeID, EntityID: "entity-handoff-api", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", TrustLevel: NodeTrustPaired},
	} {
		if _, err := store.UpsertNode(node); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := control.PutEntity(EntityInput{ID: "entity-handoff-api", DisplayName: "Handoff API", CoordinatorNodeID: identity.NodeID}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	record := packageprotocol.WorkerHandoffRecord{
		ID: "handoff-api-1", Protocol: packageprotocol.WorkerHandoffProtocolVersion,
		RequestID: "handoff-api-1", IdempotencyKey: "handoff-api-idem", WorkerID: "worker:api",
		PackageID: "xallet.io/script-runner", SourceNodeID: identity.NodeID, TargetNodeID: targetNodeID,
		Mode: packageprotocol.WorkerHandoffRestart, Stage: packageprotocol.WorkerHandoffRequested,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := control.SaveWorkerHandoff(record); err != nil {
		t.Fatal(err)
	}
	server := NewServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{}))
	handler := server.Routes()
	list := httptest.NewRecorder()
	handler.ServeHTTP(list, httptest.NewRequest(http.MethodGet, "/v1/worker-handoffs", nil))
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), "handoff-api-1") {
		t.Fatalf("list Worker handoffs: %d %s", list.Code, list.Body.String())
	}
	cancel := httptest.NewRecorder()
	cancelRequest := httptest.NewRequest(http.MethodPost, "/v1/worker-handoffs/handoff-api-1/actions", strings.NewReader(`{"action":"cancel"}`))
	cancelRequest.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(cancel, cancelRequest)
	if cancel.Code != http.StatusOK || !strings.Contains(cancel.Body.String(), `"stage":"cancelled"`) {
		t.Fatalf("cancel requested Worker handoff: %d %s", cancel.Code, cancel.Body.String())
	}
	updated, err := control.GetWorkerHandoff(record.ID)
	if err != nil || updated.Stage != packageprotocol.WorkerHandoffCancelled {
		t.Fatalf("cancel was not durable: record=%+v err=%v", updated, err)
	}
}

func TestSignedWorkerHandoffCancellationReconcilesPreparedTarget(t *testing.T) {
	storeA, _ := newRoutingTestStore(t)
	storeB, controlB := newRoutingTestStore(t)
	identityA, err := storeA.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	identityB, err := storeB.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range []struct {
		store *Store
		nodes []NodeRecordInput
	}{{storeA, []NodeRecordInput{{NodeID: identityA.NodeID, EntityID: "entity-cancel", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", TrustLevel: NodeTrustTrusted, PublicKey: identityA.PublicKey}, {NodeID: identityB.NodeID, EntityID: "entity-cancel", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", TrustLevel: NodeTrustPaired, PublicKey: identityB.PublicKey}}}, {storeB, []NodeRecordInput{{NodeID: identityB.NodeID, EntityID: "entity-cancel", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", TrustLevel: NodeTrustPaired, PublicKey: identityB.PublicKey}, {NodeID: identityA.NodeID, EntityID: "entity-cancel", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", TrustLevel: NodeTrustTrusted, PublicKey: identityA.PublicKey}}}} {
		for _, node := range entry.nodes {
			if _, err := entry.store.UpsertNode(node); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := controlB.PutEntity(EntityInput{ID: "entity-cancel", DisplayName: "Cancel", CoordinatorNodeID: identityA.NodeID}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	record := packageprotocol.WorkerHandoffRecord{
		ID: "handoff-cancel-1", Protocol: packageprotocol.WorkerHandoffProtocolVersion,
		RequestID: "handoff-cancel-1", IdempotencyKey: "handoff-cancel-idem", WorkerID: "worker:cancel",
		PackageID: "xallet.io/script-runner", SourceNodeID: identityA.NodeID, TargetNodeID: identityB.NodeID,
		Mode: packageprotocol.WorkerHandoffRestart, Stage: packageprotocol.WorkerHandoffPrepared,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := controlB.SaveWorkerHandoff(record); err != nil {
		t.Fatal(err)
	}
	input := WorkerHandoffCancelInput{HandoffID: record.ID, SourceNodeID: identityA.NodeID}
	signingIdentity, err := storeA.localIdentityForSigning()
	if err != nil {
		t.Fatal(err)
	}
	input.Signature, err = signWorkerHandoffCancel(input, signingIdentity)
	if err != nil {
		t.Fatal(err)
	}
	serverB := NewServer(HostDesktop, NewCatalog(nil), storeB, NewSupervisor(t.TempDir(), HostDesktop, storeB, &fakeRunner{}))
	request := httptest.NewRequest(http.MethodPost, "/api/worker-handoffs/"+record.ID+"/cancel", strings.NewReader(mustJSON(t, input)))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	serverB.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"stage":"cancelled"`) {
		t.Fatalf("signed target cancellation: %d %s", response.Code, response.Body.String())
	}
	updated, err := controlB.GetWorkerHandoff(record.ID)
	if err != nil || updated.Stage != packageprotocol.WorkerHandoffCancelled {
		t.Fatalf("target cancellation was not durable: record=%+v err=%v", updated, err)
	}
}

func TestWorkerHandoffResumesAfterActivationDeliveryFailure(t *testing.T) {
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
	nodeA := NodeRecordInput{NodeID: identityA.NodeID, EntityID: "entity-resume", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", TrustLevel: NodeTrustTrusted, PublicKey: identityA.PublicKey}
	nodeB := NodeRecordInput{NodeID: identityB.NodeID, EntityID: "entity-resume", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", TrustLevel: NodeTrustPaired, PublicKey: identityB.PublicKey}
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
	for _, control := range []*ControlPlane{controlA, controlB} {
		if _, err := control.PutEntity(EntityInput{ID: "entity-resume", DisplayName: "Resume", CoordinatorNodeID: identityA.NodeID}); err != nil {
			t.Fatal(err)
		}
	}
	pocket, err := storeA.UpsertPocket(PocketInput{ID: "78787878-7878-4787-8787-787878787878", Items: []PocketItemInput{{
		ID: "worker", Kind: PocketItemWorker, Plugin: &PluginReference{Source: "xallet.io/script-runner", Version: "^0.1.0"},
		Configuration: map[string]any{"command": "node"}, Approval: "local-approval", DesiredStatus: string(StatusRunning),
	}}})
	if err != nil {
		t.Fatal(err)
	}
	load, found := storeA.GetRuntimeManifest(pocket.Items[0].LoadIDs[0])
	if !found {
		t.Fatal("source Worker Load was not materialized")
	}
	workerA, workerB := &handoffWorkerPackage{}, &handoffWorkerPackage{}
	supervisorA := NewSupervisor(t.TempDir(), HostDesktop, storeA, &fakeRunner{})
	supervisorB := NewSupervisor(t.TempDir(), HostDesktop, storeB, &fakeRunner{})
	supervisorA.SetPlugin(workerA)
	supervisorB.SetPlugin(workerB)
	if _, err := supervisorA.Start(context.Background(), load); err != nil {
		t.Fatalf("start source Worker: %v", err)
	}
	grant, err := controlA.UpsertLoadGrant(LoadGrantInput{Name: "Worker resume", LoadID: load.ID, TargetNodeID: identityB.NodeID, Actions: []string{"handoff"}, Approval: ApprovalAutomatic})
	if err != nil {
		t.Fatal(err)
	}
	serverB := NewServer(HostDesktop, NewCatalog(nil), storeB, supervisorB)
	activationAttempts := 0
	controlA.client.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if strings.HasSuffix(request.URL.Path, "/activate") && activationAttempts == 0 {
			activationAttempts++
			response := httptest.NewRecorder()
			response.WriteHeader(http.StatusServiceUnavailable)
			_, _ = response.WriteString("temporary activation delivery failure")
			return response.Result(), nil
		}
		response := httptest.NewRecorder()
		serverB.Routes().ServeHTTP(response, request)
		return response.Result(), nil
	})
	enabled := true
	if _, err := controlA.UpsertEndpoint(identityB.NodeID, NodeEndpointInput{Capability: workerHandoffEndpointCapability, URL: "https://resume-target.test/api/worker-handoffs", Enabled: &enabled}); err != nil {
		t.Fatal(err)
	}
	serverA := NewServer(HostDesktop, NewCatalog(nil), storeA, supervisorA)
	_, _, _, dispatchErr := serverA.dispatchWorkerHandoff(context.Background(), controlA, load, workerHandoffStartInput{TargetNodeID: identityB.NodeID, Mode: packageprotocol.WorkerHandoffRestart, GrantID: grant.ID})
	if dispatchErr == nil {
		t.Fatal("expected the first activation delivery to fail")
	}
	handoffs, err := controlA.ListWorkerHandoffs(10)
	if err != nil || len(handoffs) != 1 || handoffs[0].Stage != packageprotocol.WorkerHandoffSourceStopped || !handoffs[0].Retryable {
		t.Fatalf("source-stopped handoff was not retained for resume: handoffs=%+v err=%v", handoffs, err)
	}
	resumed, err := serverA.resumeWorkerHandoff(context.Background(), controlA, handoffs[0])
	if err != nil || resumed.Stage != packageprotocol.WorkerHandoffCommitted {
		t.Fatalf("resume Worker handoff: record=%+v err=%v", resumed, err)
	}
	if target, err := controlB.GetWorkerHandoff(resumed.ID); err != nil || target.Stage != packageprotocol.WorkerHandoffCommitted {
		t.Fatalf("target did not commit resumed handoff: record=%+v err=%v", target, err)
	}
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	payload, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(payload)
}
