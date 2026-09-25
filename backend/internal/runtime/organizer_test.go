package runtime

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	"github.com/akive/xallet/backend/protocol/plugin"
	"github.com/google/uuid"
)

type recordingOrganizerPlugin struct {
	operations           []string
	intents              []PluginInvocation
	planRequiresApproval bool
}

func (p *recordingOrganizerPlugin) ID() string { return "xallet.io/terraform" }

func (p *recordingOrganizerPlugin) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{ID: p.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer}, Capabilities: []string{
		string(pluginprotocol.CapabilityValidate), string(pluginprotocol.CapabilityPlan), string(pluginprotocol.CapabilityApply), string(pluginprotocol.CapabilityObserve), string(pluginprotocol.CapabilityRemove),
	}}
}

func (p *recordingOrganizerPlugin) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}
func (p *recordingOrganizerPlugin) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}
func (p *recordingOrganizerPlugin) Invoke(_ context.Context, invocation PluginInvocation) (pluginprotocol.Result, error) {
	p.operations = append(p.operations, invocation.Operation)
	p.intents = append(p.intents, invocation)
	switch invocation.Operation {
	case pluginprotocol.OperationPlan:
		if p.planRequiresApproval {
			return pluginprotocol.Result{Status: "ready", Plan: &pluginprotocol.Plan{
				ID: "plan:terraform", Status: "ready", RequiresApproval: true,
				Changes: []pluginprotocol.PlanChange{{ID: "workspace:demo", Action: "update", Resource: "workspace", Summary: "update managed workspace"}},
			}}, nil
		}
		return pluginprotocol.Result{Status: "ready"}, nil
	case pluginprotocol.OperationApply:
		return pluginprotocol.Result{Status: "accepted", Message: "terraform applied", NativeID: "workspace:demo"}, nil
	case pluginprotocol.OperationObserve:
		return pluginprotocol.Result{Status: "running", Message: "terraform state observed", Endpoint: "https://example.test", Observation: &pluginprotocol.Observation{ResourceCount: 2, DesiredCount: 2, ReadyCount: 1, NativeIDs: []string{"worker:demo", "route:demo"}}}, nil
	case pluginprotocol.OperationRemove:
		return pluginprotocol.Result{Status: "stopped", Message: "terraform destroyed"}, nil
	default:
		return pluginprotocol.Result{Status: "accepted"}, nil
	}
}

func organizerItemState(view PocketView, itemID string) PocketOrganizerState {
	for _, item := range view.Items {
		if item.ID == itemID && item.OrganizerState != nil {
			return *item.OrganizerState
		}
	}
	return PocketOrganizerState{}
}

func organizerItem(plugin *recordingOrganizerPlugin, approval, desired string) PocketItemInput {
	return PocketItemInput{ID: "terraform", Kind: PocketItemOrganizer, Plugin: &PluginReference{Source: plugin.ID(), Version: "^0.1.0"}, Provider: "terraform", Project: "demo", CWD: "infra/demo", Approval: approval, DesiredStatus: desired, Configuration: map[string]any{"provider": "cloudflare"}}
}

type capabilityOnlyOrganizerPlugin struct {
	id string
}

func (p capabilityOnlyOrganizerPlugin) ID() string { return p.id }

func (p capabilityOnlyOrganizerPlugin) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: p.id, Version: "0.1.0", Protocol: pluginprotocol.Version,
		Kinds:        []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Capabilities: []string{string(pluginprotocol.CapabilityRemove)},
	}
}

func (capabilityOnlyOrganizerPlugin) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (capabilityOnlyOrganizerPlugin) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (capabilityOnlyOrganizerPlugin) Invoke(context.Context, PluginInvocation) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{Status: "stopped"}, nil
}

func TestConfiguredOrganizerSelectionUsesRequestedOperationCapability(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &recordingRunner{})
	plugin := capabilityOnlyOrganizerPlugin{id: "xallet.io/observe-only-organizer"}
	supervisor.SetPlugin(plugin)
	if err := supervisor.ApplyPluginComposition(context.Background(), []PluginManifest{{
		ID: plugin.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleOrganizer}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Capabilities: []string{string(pluginprotocol.CapabilityRemove)}, Provider: "observe-only",
	}}); err != nil {
		t.Fatal(err)
	}

	organizer := &PocketOrganizer{Provider: "observe-only"}
	if selected, found := supervisor.organizerPlugin(organizer, pluginprotocol.OperationRemove); !found || selected.ID() != plugin.ID() {
		t.Fatalf("expected remove capability to resolve selected Organizer Package: found=%t selected=%v", found, selected)
	}
	if selected, found := supervisor.organizerPlugin(organizer, pluginprotocol.OperationApply); found || selected != nil {
		t.Fatalf("expected missing apply capability to block Organizer selection: found=%t selected=%v", found, selected)
	}
}

func TestPocketOrganizerReconcilesLifecycleWithoutMaterializingOrganizerLoad(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &recordingRunner{})
	plugin := &recordingOrganizerPlugin{}
	supervisor.SetPlugin(plugin)
	pocketID := uuid.NewString()
	if _, err := store.UpsertPocket(PocketInput{ID: pocketID, Items: []PocketItemInput{
		organizerItem(plugin, "automatic", "running"),
		{ID: "worker", Kind: PocketItemVirtualizer, Organizer: "terraform", DesiredStatus: string(StatusStopped)},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := supervisor.ReconcilePocket(context.Background(), pocketID); err != nil {
		t.Fatal(err)
	}
	if got := plugin.operations; len(got) != 3 || got[0] != "validate" || got[1] != "plan" || got[2] != "apply" {
		t.Fatalf("unexpected organizer lifecycle: %v", got)
	}
	if len(plugin.intents) == 0 || plugin.intents[0].Kind != pluginprotocol.KindOrganizer || plugin.intents[0].Load.ID == "" {
		t.Fatalf("expected organizer invocation context, got %+v", plugin.intents)
	}
	if plugin.intents[0].Authorization == nil || plugin.intents[0].Authorization.PackageID != plugin.ID() || plugin.intents[0].Authorization.NodeID == "" || plugin.intents[0].Authorization.Action != pluginprotocol.OperationValidate {
		t.Fatalf("expected validate admission bound to the Organizer Package and local Node, got %+v", plugin.intents[0].Authorization)
	}
	view, ok := store.GetPocketView(pocketID)
	if !ok || organizerItemState(view, "terraform").Status != StatusRunning || organizerItemState(view, "terraform").NativeID != "workspace:demo" {
		t.Fatalf("unexpected organizer view: %+v", view)
	}
	if len(view.Loads) != 1 {
		t.Fatalf("expected only the Item Load, got %+v", view.Loads)
	}
	loadState, _ := store.Get(view.Loads[0].LoadID)
	if loadState.Status != StatusRunning || loadState.Process != nil || loadState.VirtualMachine != nil {
		t.Fatalf("expected organizer-owned Load to be observed remotely without a local runtime, got %+v", loadState)
	}
	manifest, _ := store.GetRuntimeManifest(view.Loads[0].LoadID)
	if _, err := supervisor.Start(context.Background(), manifest); err == nil || !strings.Contains(err.Error(), "managed by organizer") {
		t.Fatalf("expected direct local start to be rejected for organizer-owned Load, got %v", err)
	}
	if err := supervisor.ReconcilePocket(context.Background(), pocketID); err != nil {
		t.Fatal(err)
	}
	view, _ = store.GetPocketView(pocketID)
	if got := plugin.operations; len(got) != 4 || got[3] != "observe" || organizerItemState(view, "terraform").Observation.ReadyCount != 1 {
		t.Fatalf("expected observe after apply, got %v", got)
	}
	stopped := organizerItem(plugin, "automatic", string(StatusStopped))
	if _, err := store.UpsertPocket(PocketInput{ID: pocketID, Items: []PocketItemInput{stopped}}); err != nil {
		t.Fatal(err)
	}
	if err := supervisor.ReconcilePocket(context.Background(), pocketID); err != nil {
		t.Fatal(err)
	}
	view, _ = store.GetPocketView(pocketID)
	if got := plugin.operations; len(got) != 5 || got[4] != "remove" || organizerItemState(view, "terraform").Status != StatusStopped {
		t.Fatalf("expected organizer removal, operations=%v state=%+v", got, organizerItemState(view, "terraform"))
	}
}

func TestPocketOrganizerRequiresApprovalForApplyAndRemove(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &recordingRunner{})
	plugin := &recordingOrganizerPlugin{}
	supervisor.SetPlugin(plugin)
	pocketID := uuid.NewString()
	if _, err := store.UpsertPocket(PocketInput{ID: pocketID, Items: []PocketItemInput{
		organizerItem(plugin, "required", "running"),
		{ID: "deferred-worker", Kind: PocketItemWorker, Organizer: "terraform", DesiredStatus: string(StatusRunning), Configuration: map[string]any{"command": "echo"}},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := supervisor.ReconcilePocket(context.Background(), pocketID); err != nil {
		t.Fatal(err)
	}
	view, _ := store.GetPocketView(pocketID)
	state := organizerItemState(view, "terraform")
	if got := plugin.operations; len(got) != 2 || got[0] != "validate" || got[1] != "plan" || state.Status != StatusApprovalRequired || state.ApprovalAction != pluginprotocol.OperationApply || state.ApprovalStatus != OrganizerApprovalPending {
		t.Fatalf("expected pending apply approval, operations=%v state=%+v", got, state)
	}
	loadState, _ := store.Get(view.Loads[0].LoadID)
	if loadState.Status != StatusApprovalRequired {
		t.Fatalf("expected organizer to gate live load, got %+v", loadState)
	}
	server := newLegacyInterfaceTestServer(HostDesktop, NewCatalog(nil), store, supervisor)
	request := httptest.NewRequest(http.MethodPost, "/api/pockets/"+pocketID+"/items/terraform/organizer/approve", nil)
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatalf("expected organizer approval endpoint status 202, got %d: %s", response.Code, response.Body.String())
	}
	if err := supervisor.ReconcilePocket(context.Background(), pocketID); err != nil {
		t.Fatal(err)
	}
	view, _ = store.GetPocketView(pocketID)
	if got := plugin.operations; len(got) != 3 || got[2] != "apply" || organizerItemState(view, "terraform").Status != StatusRunning {
		t.Fatalf("expected approved apply, operations=%v state=%+v", got, organizerItemState(view, "terraform"))
	}
	if plugin.intents[2].Authorization == nil || plugin.intents[2].Authorization.Decision != packageprotocol.AuthorizationApproved || plugin.intents[2].Authorization.ApprovalID == "" {
		t.Fatalf("approved Organizer action did not carry kernel authorization: %+v", plugin.intents[2].Authorization)
	}
	stopped := organizerItem(plugin, "required", string(StatusStopped))
	if _, err := store.UpsertPocket(PocketInput{ID: pocketID, Items: []PocketItemInput{stopped}}); err != nil {
		t.Fatal(err)
	}
	if err := supervisor.ReconcilePocket(context.Background(), pocketID); err != nil {
		t.Fatal(err)
	}
	view, _ = store.GetPocketView(pocketID)
	state = organizerItemState(view, "terraform")
	if got := plugin.operations; len(got) != 3 || state.ApprovalAction != pluginprotocol.OperationRemove || state.ApprovalStatus != OrganizerApprovalPending {
		t.Fatalf("expected pending removal approval, operations=%v state=%+v", got, state)
	}
	if _, err := store.DecidePocketItemOrganizerApproval(pocketID, "terraform", state.ApprovalID, true); err != nil {
		t.Fatal(err)
	}
	if err := supervisor.ReconcilePocket(context.Background(), pocketID); err != nil {
		t.Fatal(err)
	}
	view, _ = store.GetPocketView(pocketID)
	if got := plugin.operations; len(got) != 4 || got[3] != "remove" || organizerItemState(view, "terraform").Status != StatusStopped {
		t.Fatalf("expected approved removal, operations=%v state=%+v", got, organizerItemState(view, "terraform"))
	}
}

func TestPocketOrganizerPlanCanRequireApprovalForAutomaticOrganizer(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &recordingRunner{})
	plugin := &recordingOrganizerPlugin{planRequiresApproval: true}
	supervisor.SetPlugin(plugin)
	pocketID := uuid.NewString()
	if _, err := store.UpsertPocket(PocketInput{ID: pocketID, Items: []PocketItemInput{
		organizerItem(plugin, "automatic", "running"),
	}}); err != nil {
		t.Fatal(err)
	}
	if err := supervisor.ReconcilePocket(context.Background(), pocketID); err != nil {
		t.Fatal(err)
	}
	view, _ := store.GetPocketView(pocketID)
	state := organizerItemState(view, "terraform")
	if len(plugin.operations) != 2 || state.Status != StatusApprovalRequired || state.Plan == nil || !state.Plan.RequiresApproval {
		t.Fatalf("Organizer plan approval was not persisted and enforced: operations=%v state=%+v", plugin.operations, state)
	}
	if _, err := store.DecidePocketItemOrganizerApproval(pocketID, "terraform", state.ApprovalID, true); err != nil {
		t.Fatal(err)
	}
	if err := supervisor.ReconcilePocket(context.Background(), pocketID); err != nil {
		t.Fatal(err)
	}
	view, _ = store.GetPocketView(pocketID)
	if len(plugin.operations) != 3 || plugin.operations[2] != pluginprotocol.OperationApply || organizerItemState(view, "terraform").Status != StatusRunning {
		t.Fatalf("approved Organizer plan did not proceed to apply: operations=%v state=%+v", plugin.operations, organizerItemState(view, "terraform"))
	}
}

func TestPocketSupportsMultipleOrganizerItems(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &recordingRunner{})
	plugin := &recordingOrganizerPlugin{}
	supervisor.SetPlugin(plugin)
	pocketID := uuid.NewString()
	first := organizerItem(plugin, "automatic", "running")
	second := organizerItem(plugin, "automatic", "running")
	second.ID = "kubernetes"
	second.Provider = "kubernetes"
	if _, err := store.UpsertPocket(PocketInput{ID: pocketID, Items: []PocketItemInput{
		first, second,
		{ID: "api", Kind: PocketItemContainer, Organizer: "terraform"},
		{ID: "cluster-addon", Kind: PocketItemWorker, Organizer: "kubernetes"},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := supervisor.ReconcilePocket(context.Background(), pocketID); err != nil {
		t.Fatal(err)
	}
	if len(plugin.operations) != 6 {
		t.Fatalf("expected each organizer to validate, plan, and apply, got %v", plugin.operations)
	}
	for _, invocation := range plugin.intents {
		var intent organizerIntent
		if err := json.Unmarshal(invocation.Intent, &intent); err != nil {
			t.Fatal(err)
		}
		if len(intent.Items) != 2 {
			t.Fatalf("expected each organizer intent to contain its organizer Item and selected Item, got %+v", intent.Items)
		}
	}
	view, _ := store.GetPocketView(pocketID)
	if organizerItemState(view, "terraform").Status != StatusRunning || organizerItemState(view, "kubernetes").Status != StatusRunning {
		t.Fatalf("expected both organizer Items to be running: %+v", view.Items)
	}
	if len(view.Loads) != 2 {
		t.Fatalf("expected only non-organizer Items to materialize Loads, got %d", len(view.Loads))
	}
}
