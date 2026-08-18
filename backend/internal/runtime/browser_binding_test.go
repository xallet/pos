package runtime

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"path/filepath"
	"testing"
	"time"
)

func TestBrowserBindingDrivesProxyLoadLifecycle(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatalf("put entity: %v", err)
	}
	inventory, err := control.PublishLocalRuntimeInventory(nil)
	if err != nil {
		t.Fatalf("publish inventory: %v", err)
	}
	inventory.Managers = append(inventory.Managers, HostRuntimeManager{Schema: "xallet.runtime.manager.v1", ID: browserManagerID("google-chrome"), Name: "Google Chrome", ManagerType: "browser", Capabilities: []string{"browser.runtime"}, Ownership: "observed", ObservedAt: time.Now().UTC()})
	if err := control.applyHostRuntimeInventory(inventory); err != nil {
		t.Fatalf("record browser manager: %v", err)
	}
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate browser link identity: %v", err)
	}
	if _, err := store.UpsertNode(NodeRecordInput{NodeID: "browser-link", EntityID: "entity-main", Role: NodeRoleLink, Placement: NodePlacementDevice, Platform: "chrome", Capabilities: []string{"browser.context", "browser.tabs"}, PublicKey: base64.RawStdEncoding.EncodeToString(publicKey), TrustLevel: NodeTrustPaired}); err != nil {
		t.Fatalf("upsert browser link: %v", err)
	}
	if err := control.ObserveLocalBrowserContext(ControlEvent{Kind: ControlEventBrowserContextAvailable, NodeID: "browser-link", SourceNodeID: "browser-link", Payload: map[string]any{"browser": "chrome", "capabilities": []string{"browser.context", "browser.tabs"}}, OccurredAt: time.Now().UTC()}); err != nil {
		t.Fatalf("observe context: %v", err)
	}

	pocketID := "550e8400-e29b-41d4-a716-446655440000"
	pocket, err := store.UpsertPocket(PocketInput{ID: pocketID, Name: "Browser task", Items: []PocketItemInput{{ID: "browser-use", Kind: PocketItemLayer, Source: "xallet.browser-use", DesiredStatus: "running", Uses: PocketItemUses{Browser: &PocketBrowserUse{Manager: "chrome", Capabilities: []string{"browser.tabs"}}}}}})
	if err != nil {
		t.Fatalf("upsert pocket: %v", err)
	}
	if err := store.MaterializePocketItems(); err != nil {
		t.Fatalf("materialize pocket: %v", err)
	}
	item := pocket.Items[0]
	view, ok := store.GetPocketView(pocketID)
	if !ok || len(view.Loads) != 1 {
		t.Fatalf("pocket load not materialized: %+v", view)
	}
	load, ok := store.GetRuntimeManifest(view.Loads[0].LoadID)
	if !ok {
		t.Fatal("missing proxy manifest")
	}
	if driver, err := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{}).driverFor(load); err != nil || driver.Kind != DriverBrowserContext {
		t.Fatalf("browser Item driver = %+v, %v", driver, err)
	}

	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.ReconcileOnce(t.Context(), NewCatalog(nil))
	if state, _ := store.Get(load.ID); state.Status != StatusBlocked {
		t.Fatalf("unbound browser proxy status = %s", state.Status)
	}
	candidates, err := control.BrowserContextCandidates(pocketID, item.ID)
	if err != nil || len(candidates) != 1 {
		t.Fatalf("browser candidates=%+v err=%v", candidates, err)
	}
	if _, err := control.SelectBrowserBinding(pocketID, item.ID, BrowserBindingSelectionInput{ComputerNodeID: candidates[0].ComputerNodeID, ManagerID: candidates[0].ManagerID, ContextID: candidates[0].ContextID}); err != nil {
		t.Fatalf("select binding: %v", err)
	}
	supervisor.ReconcileOnce(t.Context(), NewCatalog(nil))
	if state, _ := store.Get(load.ID); state.Status != StatusApprovalRequired {
		t.Fatalf("pending binding status = %s", state.Status)
	}
	if _, err := control.DecideBrowserBinding(pocketID, item.ID, true); err != nil {
		t.Fatalf("approve binding: %v", err)
	}
	supervisor.ReconcileOnce(t.Context(), NewCatalog(nil))
	if state, _ := store.Get(load.ID); state.Status != StatusRunning {
		t.Fatalf("approved binding status = %s", state.Status)
	}
	command, err := control.QueueBrowserInboxCommand(pocketID, item.ID, "browser.tabs", map[string]any{"command": "get_active_tab", "payload": map[string]any{}})
	if err != nil {
		t.Fatalf("queue browser command: %v", err)
	}
	poll := BrowserInboxPollInput{NodeID: "browser-link", ContextID: command.ContextID, OccurredAt: time.Now().UTC()}
	poll.Signature = base64.RawStdEncoding.EncodeToString(ed25519.Sign(privateKey, []byte(browserInboxPollSigningPayload(poll))))
	commands, err := control.PollBrowserInbox(poll)
	if err != nil || len(commands) != 1 || commands[0].ID != command.ID {
		t.Fatalf("poll inbox commands=%+v err=%v", commands, err)
	}
	result := BrowserInboxResultInput{NodeID: "browser-link", ContextID: command.ContextID, CommandID: command.ID, Success: true, ResultJSON: `{"ok":true}`, OccurredAt: time.Now().UTC()}
	result.Signature = base64.RawStdEncoding.EncodeToString(ed25519.Sign(privateKey, []byte(browserInboxResultSigningPayload(result))))
	if err := control.CompleteBrowserInboxCommand(result); err != nil {
		t.Fatalf("complete inbox command: %v", err)
	}

	updated, err := control.GetHostRuntimeInventory(inventory.NodeID)
	if err != nil {
		t.Fatalf("get inventory: %v", err)
	}
	updated.Computer.BrowserContexts[0].ObservedAt = time.Now().UTC().Add(-browserContextFreshFor - time.Second)
	if err := control.applyHostRuntimeInventory(updated); err != nil {
		t.Fatalf("stale context: %v", err)
	}
	supervisor.ReconcileOnce(t.Context(), NewCatalog(nil))
	if state, _ := store.Get(load.ID); state.Status != StatusBlocked {
		t.Fatalf("stale browser context status = %s", state.Status)
	}
}

func TestBrowserUseRequiresBrowserUseLayer(t *testing.T) {
	_, err := normalizePocketItems([]PocketItemInput{{ID: "bad", Kind: PocketItemLayer, Source: "other", Uses: PocketItemUses{Browser: &PocketBrowserUse{Capabilities: []string{"browser.tabs"}}}}}, nil)
	if err == nil {
		t.Fatal("expected uses.browser restriction")
	}
}
