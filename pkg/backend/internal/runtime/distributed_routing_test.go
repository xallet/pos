package runtime

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestMainPeerSynchronizesControlPlaneMutations(t *testing.T) {
	store, control := newRoutingTestStore(t)
	_ = control
	node, err := store.UpsertNode(NodeRecordInput{NodeID: "desktop", EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", TrustLevel: NodeTrustTrusted})
	if err != nil {
		t.Fatal(err)
	}
	if !isMainPeer(node) || !isSynchronizingPeer(node) {
		t.Fatalf("unexpected peer topology: %#v", node)
	}
}

func TestHostSyncPeersExchangeSignedControlPlaneMutations(t *testing.T) {
	storeA, controlA := newRoutingTestStore(t)
	storeB, controlB := newRoutingTestStore(t)
	identityA, _ := storeA.LocalIdentity()
	identityB, _ := storeB.LocalIdentity()
	_, _ = controlA.PutEntity(EntityInput{ID: "entity-1", DisplayName: "Entity"})
	_, _ = controlB.PutEntity(EntityInput{ID: "entity-1", DisplayName: "Entity"})
	nodeA := NodeRecordInput{NodeID: identityA.NodeID, EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "cloud-a", TrustLevel: NodeTrustPaired, PublicKey: identityA.PublicKey, RPCCertificate: identityA.RPCCertificate}
	nodeB := NodeRecordInput{NodeID: identityB.NodeID, EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "cloud-b", TrustLevel: NodeTrustPaired, PublicKey: identityB.PublicKey, RPCCertificate: identityB.RPCCertificate}
	_, _ = storeA.UpsertNode(nodeA)
	peerB, _ := storeA.UpsertNode(nodeB)
	_, _ = storeB.UpsertNode(nodeB)
	_, _ = storeB.UpsertNode(nodeA)
	serverB := NewServer(HostDesktop, NewCatalog(nil), storeB, NewSupervisor(t.TempDir(), HostDesktop, storeB, &fakeRunner{}))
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
	if _, err := controlA.UpsertEndpoint(peerB.NodeID, NodeEndpointInput{Capability: nodeControlEndpointCapability, URL: rpcURL, Enabled: &enabled}); err != nil {
		t.Fatal(err)
	}
	account, err := controlA.UpsertAccount(AccountLinkInput{AdapterID: "whatsapp", Provider: "whatsapp", ProviderAccountID: "+234", Label: "Shared", Status: AccountActive})
	if err != nil {
		t.Fatal(err)
	}
	if err = controlA.syncReplicationPeer(context.Background(), peerB); err != nil {
		t.Fatal(err)
	}
	accounts, err := controlB.ListAccountLinks()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, value := range accounts {
		if value.ID == account.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("replicated account %s not found in %#v", account.ID, accounts)
	}
}

func TestReplicatedComputerInventoryWakesPocketReconciliation(t *testing.T) {
	storeA, controlA := newRoutingTestStore(t)
	storeB, controlB := newRoutingTestStore(t)
	identityA, _ := storeA.LocalIdentity()
	identityB, _ := storeB.LocalIdentity()
	for _, control := range []*ControlPlane{controlA, controlB} {
		if _, err := control.PutEntity(EntityInput{ID: "entity-1", DisplayName: "Entity"}); err != nil {
			t.Fatal(err)
		}
	}
	nodeA := NodeRecordInput{NodeID: identityA.NodeID, EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", TrustLevel: NodeTrustTrusted, PublicKey: identityA.PublicKey}
	nodeB := NodeRecordInput{NodeID: identityB.NodeID, EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", TrustLevel: NodeTrustTrusted, PublicKey: identityB.PublicKey}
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
	inventory := HostRuntimeInventory{
		Schema: "xallet.runtime.inventory.v1", NodeID: identityA.NodeID, EntityID: "entity-1", Computer: Computer{Schema: computerSchema},
		Engines: []EngineInventory{{EngineID: EnginePodman, Available: true, Health: "healthy", ObservedAt: time.Now().UTC()}}, ObservedAt: time.Now().UTC(),
	}
	if err := controlA.applyHostRuntimeInventory(inventory); err != nil {
		t.Fatal(err)
	}
	controlA.recordReplicationValue("HOST_RUNTIME_INVENTORY_UPDATED", inventory.NodeID, inventory.EntityID, inventory)
	allEvents, _, err := controlA.ListReplicationEvents(0, 10)
	if err != nil {
		t.Fatal(err)
	}
	events := []ReplicationEvent{}
	for _, event := range allEvents {
		if event.Kind == "HOST_RUNTIME_INVENTORY_UPDATED" {
			events = append(events, event)
		}
	}
	if len(events) != 1 || events[0].Kind != "HOST_RUNTIME_INVENTORY_UPDATED" {
		t.Fatalf("expected one Computer inventory event, got %+v", allEvents)
	}
	sourceNodeID, signature, err := controlA.SignReplicationBatch(events)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(ReplicationBatchInput{SourceNodeID: sourceNodeID, Events: events, Signature: signature})
	if err != nil {
		t.Fatal(err)
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, storeB, &fakeRunner{})
	server := NewServer(HostDesktop, NewCatalog(nil), storeB, supervisor)
	request := httptest.NewRequest(http.MethodPost, "/api/replication/events", bytes.NewReader(body))
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("replicate Computer inventory: status %d body %s", response.Code, response.Body.String())
	}
	select {
	case <-supervisor.reconcileWake:
		// Expected: an applied peer Computer inventory wakes Pocket reconciliation.
	default:
		t.Fatal("replicated Computer inventory must wake Pocket reconciliation")
	}
}

func TestReplicationPocketReconciliationWakeKinds(t *testing.T) {
	events := []ReplicationEvent{
		{ID: "inventory", Kind: "HOST_RUNTIME_INVENTORY_UPDATED"},
		{ID: "intent", Kind: "POCKET_INTENT_UPDATED"},
		{ID: "placement", Kind: "LOAD_PLACEMENT_UPDATED"},
		{ID: "replicas", Kind: "LOAD_REPLICA_SET_UPDATED"},
		{ID: "observation", Kind: "LOAD_OBSERVATION_UPDATED"},
		{ID: "route", Kind: "ROUTE_LEASE_UPDATED"},
	}
	for _, id := range []string{"inventory", "intent", "placement", "replicas", "observation", "route"} {
		if !replicationAffectsPocketReconciliation(events, []string{id}) {
			t.Fatalf("replicated %s must wake Pocket reconciliation", id)
		}
	}
	if replicationAffectsPocketReconciliation(events, []string{"missing"}) {
		t.Fatal("unapplied replication events must not wake reconciliation")
	}
}

func TestSignedReplicationAppliesPortablePocketIntentInertly(t *testing.T) {
	storeA, controlA := newRoutingTestStore(t)
	storeB, controlB := newRoutingTestStore(t)
	identityA, _ := storeA.LocalIdentity()
	identityB, _ := storeB.LocalIdentity()
	for _, control := range []*ControlPlane{controlA, controlB} {
		if _, err := control.PutEntity(EntityInput{ID: "entity-1", DisplayName: "Entity"}); err != nil {
			t.Fatal(err)
		}
	}
	nodeA := NodeRecordInput{NodeID: identityA.NodeID, EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", TrustLevel: NodeTrustTrusted, PublicKey: identityA.PublicKey}
	nodeB := NodeRecordInput{NodeID: identityB.NodeID, EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", TrustLevel: NodeTrustTrusted, PublicKey: identityB.PublicKey}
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
	pocket, err := storeA.UpsertPocket(PocketInput{
		ID: "45454545-4545-4545-8545-454545454545",
		Items: []PocketItemInput{{
			ID: "worker", Kind: PocketItemWorker, Source: "worker", DesiredStatus: string(StatusRunning),
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	controlA.recordReplicationValue("POCKET_INTENT_UPDATED", pocket.PocketID, "entity-1", pocketIntentFromRecord(pocket))
	events, _, err := controlA.ListReplicationEvents(0, 100)
	if err != nil {
		t.Fatal(err)
	}
	values := make([]ReplicationEvent, 0, 1)
	for _, event := range events {
		if event.Kind == "POCKET_INTENT_UPDATED" {
			values = append(values, event)
		}
	}
	if len(values) != 1 {
		t.Fatalf("expected one Pocket intent replication event, got %+v", events)
	}
	sourceNodeID, signature, err := controlA.SignReplicationBatch(values)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := controlB.IngestReplication(ReplicationBatchInput{SourceNodeID: sourceNodeID, Events: values, Signature: signature}); err != nil {
		t.Fatalf("ingest signed Pocket intent: %v", err)
	}
	replicated, found := storeB.GetPocketRecord(pocket.PocketID)
	if !found || len(replicated.Items) != 1 || replicated.Items[0].DesiredStatus != string(StatusRunning) {
		t.Fatalf("portable Pocket intent was not replicated: %+v found=%t", replicated, found)
	}
	state, found := storeB.Get(replicated.Items[0].LoadIDs[0])
	if !found || state.DesiredStatus != StatusStopped || state.Status != StatusStopped {
		t.Fatalf("replicated Pocket Load was not inert: %+v found=%t", state, found)
	}
}

func TestCoordinatorDispatchesPocketLoadToFreshTargetWithoutReplicationRace(t *testing.T) {
	service := Manifest{ID: "a1a1a1a1-a1a1-41a1-81a1-a1a1a1a1a1a1", ServiceID: "remote-worker", Hosts: map[HostKind]HostTarget{
		HostDesktop: {Enabled: true, Driver: &Driver{Kind: DriverOCI, Image: "example/remote-worker:1", Engine: EnginePlacement{Pin: EngineDocker}}},
	}}
	catalog := NewCatalog([]Manifest{service})
	storeA, controlA := newRoutingTestStore(t)
	storeB, controlB := newRoutingTestStore(t)
	storeA.catalog, storeB.catalog = catalog, catalog
	identityA, _ := storeA.LocalIdentity()
	identityB, _ := storeB.LocalIdentity()
	nodeA := NodeRecordInput{NodeID: identityA.NodeID, EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", TrustLevel: NodeTrustTrusted, PublicKey: identityA.PublicKey, RPCCertificate: identityA.RPCCertificate}
	nodeB := NodeRecordInput{NodeID: identityB.NodeID, EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", TrustLevel: NodeTrustTrusted, PublicKey: identityB.PublicKey, RPCCertificate: identityB.RPCCertificate}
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
		if _, err := control.PutEntity(EntityInput{ID: "entity-1", DisplayName: "Entity", CoordinatorNodeID: identityA.NodeID}); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	targetInventory := HostRuntimeInventory{NodeID: identityB.NodeID, EntityID: "entity-1", Engines: []EngineInventory{{EngineID: EngineDocker, Available: true, Health: "healthy", Capabilities: []string{"image.oci"}}}, ObservedAt: now}
	if err := controlA.applyHostRuntimeInventory(targetInventory); err != nil {
		t.Fatal(err)
	}
	if err := controlB.applyHostRuntimeInventory(targetInventory); err != nil {
		t.Fatal(err)
	}
	pocket, err := storeA.UpsertPocket(PocketInput{ID: "b2b2b2b2-b2b2-42b2-82b2-b2b2b2b2b2b2", Items: []PocketItemInput{{
		ID: "worker", Kind: PocketItemContainer, Source: service.ServiceID, DesiredStatus: string(StatusRunning),
	}}})
	if err != nil {
		t.Fatal(err)
	}
	loadID := pocket.Items[0].LoadIDs[0]
	load, found := storeA.GetRuntimeManifest(loadID)
	if !found {
		t.Fatal("source Pocket Load was not materialized")
	}
	placement, err := controlA.PlanLoadPlacement(load, load.Hosts[HostDesktop].Driver, LoadPlacementInput{PreferredNodeID: identityB.NodeID})
	if err != nil {
		t.Fatal(err)
	}
	grant, err := controlA.UpsertLoadGrant(LoadGrantInput{Name: "remote start", LoadID: loadID, Actions: []string{"start"}, Approval: ApprovalAutomatic})
	if err != nil {
		t.Fatal(err)
	}
	approval, authorized, err := controlA.AuthorizePocketAction(load, placement, "start", grant.ID, "")
	if err != nil || !authorized || approval.Status != LoadApprovalApproved {
		t.Fatalf("authorize coordinator dispatch: approval=%+v authorized=%t err=%v", approval, authorized, err)
	}
	operations := []string{}
	var operationsMu sync.Mutex
	supervisorB := NewSupervisor(t.TempDir(), HostDesktop, storeB, &fakeRunner{})
	supervisorB.SetOCIRuntime(
		NewEngineRegistry(staticEngineProbe{inventory: targetInventory.Engines[0]}),
		NewContainerEngineRegistry(&fakeContainerEngine{id: EngineDocker, mu: &operationsMu, ops: &operations}),
	)
	serverB := NewServer(HostDesktop, catalog, storeB, supervisorB)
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
	if _, err := controlA.UpsertEndpoint(identityB.NodeID, NodeEndpointInput{Capability: nodeControlEndpointCapability, URL: rpcURL, Enabled: &enabled}); err != nil {
		t.Fatal(err)
	}
	serverA := NewServer(HostDesktop, catalog, storeA, NewSupervisor(t.TempDir(), HostDesktop, storeA, &fakeRunner{}))
	command, err := serverA.dispatchRemoteLoadCommand(context.Background(), controlA, loadID, StatusRunning, approval.ID)
	if err != nil || command.Status != "desired-recorded" || command.TargetNodeID != identityB.NodeID {
		t.Fatalf("dispatch Pocket command: command=%+v err=%v", command, err)
	}
	targetPocket, found := storeB.GetPocketRecord(pocket.PocketID)
	if !found || len(targetPocket.Items) != 1 || targetPocket.Items[0].ID != "worker" {
		t.Fatalf("target did not admit portable Pocket intent: %+v found=%t", targetPocket, found)
	}
	state, found := storeB.Get(loadID)
	if !found || state.DesiredStatus != StatusRunning {
		t.Fatalf("target did not record desired remote Load state: %+v found=%t", state, found)
	}
	if _, err := controlB.GetLoadApproval(approval.ID); err != nil {
		t.Fatalf("target did not admit inline approved authorization: %v", err)
	}
	lease, err := controlB.GetLoadLease(loadID)
	if err != nil || lease.HolderNodeID != identityB.NodeID || lease.PocketID != pocket.PocketID {
		t.Fatalf("target did not acquire Pocket Load lease: %+v err=%v", lease, err)
	}
}

func TestAccountBindingsDeduplicateProviderEventAndSelectPriority(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-1", DisplayName: "Ada"}); err != nil {
		t.Fatal(err)
	}
	account, err := control.UpsertAccount(AccountLinkInput{AdapterID: "baileys", Provider: "whatsapp", ProviderAccountID: "+234", Label: "WhatsApp", Status: AccountActive})
	if err != nil {
		t.Fatal(err)
	}
	sameAccount, err := control.UpsertAccount(AccountLinkInput{AdapterID: "meta-webhook", Provider: "whatsapp", ProviderAccountID: "+234", Label: "WhatsApp", Status: AccountActive})
	if err != nil {
		t.Fatal(err)
	}
	if sameAccount.ID != account.ID {
		t.Fatalf("different adapters must resolve to one logical account: %s != %s", sameAccount.ID, account.ID)
	}
	desktop, err := store.UpsertNode(NodeRecordInput{NodeID: "desktop", EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", TrustLevel: NodeTrustTrusted})
	if err != nil {
		t.Fatal(err)
	}
	cloud, err := store.UpsertNode(NodeRecordInput{NodeID: "cloud", EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "cloud", TrustLevel: NodeTrustTrusted})
	if err != nil {
		t.Fatal(err)
	}
	desktopBinding, err := control.UpsertAccountBinding(account.ID, AccountBindingInput{NodeID: desktop.NodeID, AdapterID: "baileys", SessionRef: "desktop-session", Capabilities: []string{"whatsapp.receive", "whatsapp.send"}, Status: BindingOnline, Priority: 10})
	if err != nil {
		t.Fatal(err)
	}
	cloudBinding, err := control.UpsertAccountBinding(account.ID, AccountBindingInput{NodeID: cloud.NodeID, AdapterID: "meta-webhook", ProviderAccountID: "234@s.whatsapp.net", SessionRef: "cloud-session", Capabilities: []string{"whatsapp.receive", "whatsapp.send"}, Status: BindingOnline, Priority: 20})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = control.UpsertEndpoint(desktop.NodeID, NodeEndpointInput{Capability: "whatsapp.send", URL: "http://127.0.0.1:18080/send"})
	_, _ = control.UpsertEndpoint(cloud.NodeID, NodeEndpointInput{Capability: "whatsapp.send", URL: "https://cloud.example/send"})
	grant, err := control.UpsertGrant(GrantInput{Name: "Message", AccountLinkID: account.ID, EventTypes: []string{"message"}, AllowedFields: []string{"text"}, Approval: ApprovalAutomatic})
	if err != nil {
		t.Fatal(err)
	}
	_, err = control.UpsertRoute(RouteInput{Name: "WhatsApp action", AccountLinkID: account.ID, EventType: "message", GrantID: grant.ID, TargetCapability: "whatsapp.send"})
	if err != nil {
		t.Fatal(err)
	}
	semanticIdentity := map[string]any{"conversation": "chat-7", "sender": "+1555", "messageTime": "2026-07-25T09:30:00Z", "text": "hello"}
	first := store.IngestEvent(ChannelEventInput{ID: "desktop-event", AdapterID: "baileys", Provider: "whatsapp", ProviderAccountID: "+234", ProviderEventID: "baileys-91", Identity: semanticIdentity, AccountBindingID: desktopBinding.ID, SourceNodeID: desktop.NodeID, EventType: "message", Text: "hello", Payload: map[string]any{"key": map[string]any{"id": "baileys-91"}, "message": map[string]any{"conversation": "hello"}}})
	if err = control.RouteEvent(first); err != nil {
		t.Fatal(err)
	}
	second := store.IngestEvent(ChannelEventInput{ID: "cloud-event", AdapterID: "meta-webhook", Provider: "whatsapp", ProviderAccountID: "234@s.whatsapp.net", ProviderEventID: "webhook-55", Identity: semanticIdentity, AccountBindingID: cloudBinding.ID, SourceNodeID: cloud.NodeID, EventType: "message", Text: "hello", Payload: map[string]any{"entry": []any{map[string]any{"id": "webhook-55", "body": "hello"}}}})
	if err = control.RouteEvent(second); err != nil {
		t.Fatal(err)
	}
	deliveries, err := control.ListDeliveries()
	if err != nil {
		t.Fatal(err)
	}
	if len(deliveries) != 1 {
		t.Fatalf("expected one deduplicated delivery, got %d", len(deliveries))
	}
	if deliveries[0].ContentID == "" || deliveries[0].ContentID[:1] != "b" || deliveries[0].EventID != deliveries[0].ContentID {
		t.Fatalf("expected CID-addressed delivery, got %#v", deliveries[0])
	}
	var observations int
	if err = control.db.QueryRow(`SELECT COUNT(*) FROM event_observations`).Scan(&observations); err != nil {
		t.Fatal(err)
	}
	if observations != 2 {
		t.Fatalf("expected two binding observations, got %d", observations)
	}
	var payloadCIDs int
	if err = control.db.QueryRow(`SELECT COUNT(DISTINCT payload_cid) FROM event_observations`).Scan(&payloadCIDs); err != nil {
		t.Fatal(err)
	}
	if payloadCIDs != 2 {
		t.Fatalf("expected two distinct adapter payload CIDs, got %d", payloadCIDs)
	}
	var canonicalEvents int
	if err = control.db.QueryRow(`SELECT COUNT(*) FROM canonical_events`).Scan(&canonicalEvents); err != nil {
		t.Fatal(err)
	}
	if canonicalEvents != 1 {
		t.Fatalf("expected one canonical event, got %d", canonicalEvents)
	}
	endpoint, node, err := control.selectEndpoint(deliveries[0])
	if err != nil {
		t.Fatal(err)
	}
	if node.NodeID != cloud.NodeID || endpoint.URL != "https://cloud.example/send" {
		t.Fatalf("expected priority cloud binding, got node=%s endpoint=%s", node.NodeID, endpoint.URL)
	}
	if _, err = control.PutEntity(EntityInput{ID: "entity-1", DisplayName: "Ada", CoordinatorNodeID: cloud.NodeID}); err != nil {
		t.Fatal(err)
	}
	if worked, err := control.deliverNext(t.Context()); err != nil || worked {
		t.Fatalf("non-coordinator desktop authority should not execute: worked=%v err=%v", worked, err)
	}
}

func TestSignedReplicationAppliesAccountMutation(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-1", DisplayName: "Ada"}); err != nil {
		t.Fatal(err)
	}
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.UpsertNode(NodeRecordInput{NodeID: "cloud", EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "cloud", TrustLevel: NodeTrustPaired, PublicKey: base64.RawStdEncoding.EncodeToString(publicKey)})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	account := AccountLink{ID: "acct-shared", EntityID: "entity-1", AdapterID: "whatsapp", Provider: "whatsapp", ProviderAccountID: "+234", Label: "Cloud WhatsApp", Status: AccountActive, CreatedAt: now, UpdatedAt: now}
	body, _ := json.Marshal(account)
	event := ReplicationEvent{ID: "rep-cloud-1", OriginNodeID: "cloud", EntityID: "entity-1", Kind: "ACCOUNT_LINK_UPDATED", ResourceID: account.ID, Body: body, OccurredAt: now}
	events := []ReplicationEvent{event}
	eventsJSON, _ := json.Marshal(events)
	digest := sha256.Sum256(eventsJSON)
	signature := ed25519.Sign(privateKey, []byte("xallet-replication-v1\ncloud\n"+base64.RawStdEncoding.EncodeToString(digest[:])))
	result, err := control.IngestReplication(ReplicationBatchInput{SourceNodeID: "cloud", Events: events, Signature: base64.RawStdEncoding.EncodeToString(signature)})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Applied) != 1 {
		t.Fatalf("expected applied event, got %#v", result)
	}
	accounts, err := control.ListAccountLinks()
	if err != nil {
		t.Fatal(err)
	}
	if len(accounts) != 1 || accounts[0].ID != account.ID {
		t.Fatalf("replicated account missing: %#v", accounts)
	}
	result, err = control.IngestReplication(ReplicationBatchInput{SourceNodeID: "cloud", Events: events, Signature: base64.RawStdEncoding.EncodeToString(signature)})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Duplicates) != 1 {
		t.Fatalf("expected duplicate event, got %#v", result)
	}
}
