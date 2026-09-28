package runtime

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"path/filepath"
	"testing"
	"time"
)

func TestLinkBindingDrivesProxyLoadLifecycle(t *testing.T) {
	now := time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	control.now = func() time.Time { return now }
	disableLinkBindingHostProbeFallbacks(control)
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatalf("put entity: %v", err)
	}
	inventory, err := control.PublishLocalRuntimeInventory(nil)
	if err != nil {
		t.Fatalf("publish inventory: %v", err)
	}
	packageID := "package:manager/editor"
	inventory.Packages = append(inventory.Packages, HostRuntimePackage{Schema: "xallet.runtime.package.v1", ID: packageID, Name: "Editor", Roles: []PackageRole{PackageRoleManager}, SourceKind: "link-provider", Capabilities: []string{"editor.runtime"}, Ownership: "observed", Status: "available", ObservedAt: now})
	if err := control.applyHostRuntimeInventory(inventory); err != nil {
		t.Fatalf("record Link Package: %v", err)
	}
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate Link identity: %v", err)
	}
	if _, err := store.UpsertNode(NodeRecordInput{NodeID: "editor-link", EntityID: "entity-main", PeerRole: PeerRoleLink, Placement: NodePlacementDevice, Platform: "editor", Capabilities: []string{"link.context", "editor.selection"}, PublicKey: base64.RawStdEncoding.EncodeToString(publicKey), TrustLevel: NodeTrustPaired}); err != nil {
		t.Fatalf("upsert Link peer: %v", err)
	}
	if err := control.ObserveLocalLinkContext(ControlEvent{Kind: ControlEventLinkContextAvailable, NodeID: "editor-link", SourceNodeID: "editor-link", Payload: map[string]any{"packageId": packageID, "contextId": "editor-context", "capabilities": []string{"link.context", "editor.selection"}}, OccurredAt: now}); err != nil {
		t.Fatalf("observe context: %v", err)
	}

	pocketID := "550e8400-e29b-41d4-a716-446655440000"
	pocket, err := store.UpsertPocket(PocketInput{ID: pocketID, Name: "Editor task", Items: []PocketItemInput{{ID: "link-use", Kind: PocketItemWorker, Source: "xallet.editor-use", DesiredStatus: "running", Uses: PocketItemUses{Link: &PocketLinkUse{PackageID: packageID, Capabilities: []string{"editor.selection"}}}}}})
	if err != nil {
		t.Fatalf("upsert pocket: %v", err)
	}
	if err := store.MaterializePocketItems(); err != nil {
		t.Fatalf("materialize pocket: %v", err)
	}
	item := pocket.Items[0]
	view, ok := store.GetPocketView(pocketID)
	if !ok || len(view.Loads) != 1 {
		t.Fatalf("pocket Load not materialized: %+v", view)
	}
	load, ok := store.GetRuntimeManifest(view.Loads[0].LoadID)
	if !ok {
		t.Fatal("missing proxy manifest")
	}
	if driver, err := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{}).driverFor(load); err != nil || driver.Kind != DriverLinkContext {
		t.Fatalf("Link Item driver = %+v, %v", driver, err)
	}

	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.now = func() time.Time { return now }
	// This test supplies its own deterministic Package/context graph; the
	// periodic host monitor is covered separately.
	supervisor.lastComputerRefresh = supervisor.now()
	if err := supervisor.ReconcilePocket(t.Context(), pocketID); err != nil {
		t.Fatalf("reconcile unbound Link Pocket: %v", err)
	}
	if state, _ := store.Get(load.ID); state.Status != StatusBlocked {
		t.Fatalf("unbound Link proxy status = %s", state.Status)
	}
	loadViews, err := control.ListComputerLoadViews(inventory.NodeID)
	if err != nil || len(loadViews) != 1 || loadViews[0].LoadID != load.ID || loadViews[0].PlacementState != ComputerLoadPlacementUnplanned || loadViews[0].Status != StatusBlocked {
		t.Fatalf("unbound Link proxy must be observable as local unplanned work: views=%+v err=%v", loadViews, err)
	}
	candidates, err := control.LinkContextCandidates(pocketID, item.ID)
	if err != nil || len(candidates) != 1 {
		t.Fatalf("Link candidates=%+v err=%v", candidates, err)
	}
	if _, err := control.SelectLinkBinding(pocketID, item.ID, LinkBindingSelectionInput{ComputerNodeID: candidates[0].ComputerNodeID, PackageID: candidates[0].PackageID, ContextID: candidates[0].ContextID}); err != nil {
		t.Fatalf("select binding: %v", err)
	}
	audit, auditErr := control.ListAudit()
	if auditErr != nil || !containsLinkResolutionAudit(audit, pocketID+":"+item.ID, candidates[0].ComputerNodeID, candidates[0].PackageID) {
		t.Fatalf("Link binding must retain kernel Package/Node resolution: %+v, %v", audit, auditErr)
	}
	supervisor.ReconcileOnce(t.Context(), NewCatalog(nil))
	if state, _ := store.Get(load.ID); state.Status != StatusApprovalRequired {
		t.Fatalf("pending binding status = %s", state.Status)
	}
	if _, err := control.DecideLinkBinding(pocketID, item.ID, true); err != nil {
		t.Fatalf("approve binding: %v", err)
	}
	supervisor.ReconcileOnce(t.Context(), NewCatalog(nil))
	if state, _ := store.Get(load.ID); state.Status != StatusRunning {
		t.Fatalf("approved binding status = %s", state.Status)
	}
	loadViews, err = control.ListComputerLoadViews(inventory.NodeID)
	if err != nil || len(loadViews) != 1 || loadViews[0].PlacementState != ComputerLoadPlacementUnplanned || loadViews[0].Status != StatusRunning {
		t.Fatalf("approved Link proxy observation: views=%+v err=%v", loadViews, err)
	}
	command, err := control.QueueLinkCommand(pocketID, item.ID, "editor.selection", map[string]any{"action": "get_selection"})
	if err != nil {
		t.Fatalf("queue Link command: %v", err)
	}
	poll := LinkCommandPollInput{NodeID: "editor-link", ContextID: command.ContextID, OccurredAt: now}
	poll.Signature = base64.RawStdEncoding.EncodeToString(ed25519.Sign(privateKey, []byte(linkCommandPollSigningPayload(poll))))
	commands, err := control.PollLinkCommands(poll)
	if err != nil || len(commands) != 1 || commands[0].ID != command.ID {
		t.Fatalf("poll Link commands=%+v err=%v", commands, err)
	}
	result := LinkCommandResultInput{NodeID: "editor-link", ContextID: command.ContextID, CommandID: command.ID, Success: true, ResultJSON: `{"ok":true}`, OccurredAt: now}
	result.Signature = base64.RawStdEncoding.EncodeToString(ed25519.Sign(privateKey, []byte(linkCommandResultSigningPayload(result))))
	if err := control.CompleteLinkCommand(result); err != nil {
		t.Fatalf("complete Link command: %v", err)
	}

	updated, err := control.GetHostRuntimeInventory(inventory.NodeID)
	if err != nil {
		t.Fatalf("get inventory: %v", err)
	}
	updated.Computer.LinkContexts[0].ObservedAt = now.Add(-linkContextFreshFor - time.Second)
	if err := control.applyHostRuntimeInventory(updated); err != nil {
		t.Fatalf("stale context: %v", err)
	}
	if _, changed, err := control.MarkLocalStaleLinkContexts(); err != nil || !changed {
		t.Fatalf("materialize stale Link context: changed=%t err=%v", changed, err)
	}
	updated, err = control.GetHostRuntimeInventory(inventory.NodeID)
	if err != nil || updated.Computer.LinkContexts[0].Status != "stale" {
		t.Fatalf("expected stale context observation, inventory=%+v err=%v", updated.Computer.LinkContexts, err)
	}
	supervisor.ReconcileOnce(t.Context(), NewCatalog(nil))
	if state, _ := store.Get(load.ID); state.Status != StatusBlocked {
		t.Fatalf("stale Link context status = %s", state.Status)
	}
}

func containsLinkResolutionAudit(entries []AuditEntry, resourceID, nodeID, packageID string) bool {
	for _, entry := range entries {
		if entry.Kind != "LINK_BINDING_RESOLVED" || entry.ResourceID != resourceID {
			continue
		}
		resolution, ok := entry.Details["resolution"].(map[string]any)
		if ok && resolution["status"] == "resolved" && resolution["selectedNodeId"] == nodeID && resolution["selectedPackageId"] == packageID {
			return true
		}
	}
	return false
}

func TestLinkHeartbeatDoesNotRefreshComputerInventory(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	disableLinkBindingHostProbeFallbacks(control)
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatal(err)
	}
	inventory, err := control.PublishLocalRuntimeInventory(nil)
	if err != nil {
		t.Fatal(err)
	}
	packageID := "package:manager/editor"
	inventory.Packages = append(inventory.Packages, HostRuntimePackage{Schema: "xallet.runtime.package.v1", ID: packageID, Name: "Editor", Roles: []PackageRole{PackageRoleManager}, SourceKind: "link-provider", Ownership: "observed", Status: "available", ObservedAt: time.Now().UTC()})
	inventory.ObservedAt = time.Now().UTC().Add(-runtimeInventoryFreshness - time.Second)
	if err := control.applyHostRuntimeInventory(inventory); err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpsertNode(NodeRecordInput{NodeID: "editor-link", EntityID: "entity-main", PeerRole: PeerRoleLink, Placement: NodePlacementDevice, Platform: "editor", Capabilities: []string{"link.context"}, TrustLevel: NodeTrustPaired}); err != nil {
		t.Fatal(err)
	}
	if err := control.ObserveLocalLinkContext(ControlEvent{Kind: ControlEventLinkContextAvailable, NodeID: "editor-link", SourceNodeID: "editor-link", Payload: map[string]any{"packageId": packageID, "contextId": "editor-context", "capabilities": []string{"link.context"}}, OccurredAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	updated, err := control.GetHostRuntimeInventory(inventory.NodeID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Computer.Health.Status != "stale" || updated.Computer.Health.InventoryFresh || len(updated.Computer.LinkContexts) != 1 || updated.Computer.LinkContexts[0].Status != "available" {
		t.Fatalf("Link heartbeat must not refresh Computer runtime health: %+v", updated.Computer)
	}
}

func TestLinkUseIsProviderNeutral(t *testing.T) {
	_, err := normalizePocketItems([]PocketItemInput{{ID: "valid", Kind: PocketItemWorker, Source: "any-package", Uses: PocketItemUses{Link: &PocketLinkUse{PackageID: "package:manager/editor", Capabilities: []string{"editor.selection"}}}}}, nil)
	if err != nil {
		t.Fatalf("generic Link use should be accepted: %v", err)
	}
}

func disableLinkBindingHostProbeFallbacks(control *ControlPlane) {
	control.SetBuilderPackageFallback(false)
	control.SetComputerPackageFallback(false)
	control.SetInstallerPackageFallback(false)
	control.SetOCIPackageFallback(false)
	control.SetVirtualizerPackageFallback(false)
	control.SetComputerProcessPackageFallback(false)
	control.SetDisplayPackageFallback(false)
}
