package runtime

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/akive/xallet/backend/internal/pluginprotocol"
	"github.com/google/uuid"
)

type recordingOrganizerPlugin struct {
	operations []string
	intents    []PluginInvocation
}

func (p *recordingOrganizerPlugin) ID() string { return "xallet.io/terraform" }

func (p *recordingOrganizerPlugin) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID:       p.ID(),
		Version:  "0.1.0",
		Protocol: pluginprotocol.Version,
		Kinds:    []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Capabilities: []string{
			string(pluginprotocol.CapabilityValidate),
			string(pluginprotocol.CapabilityPlan),
			string(pluginprotocol.CapabilityApply),
			string(pluginprotocol.CapabilityObserve),
			string(pluginprotocol.CapabilityRemove),
		},
	}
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

func TestPocketOrganizerReconcilesLifecycleWithoutMaterializingOrganizerLoad(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &recordingRunner{})
	plugin := &recordingOrganizerPlugin{}
	supervisor.SetPlugin(plugin)
	pocketID := uuid.NewString()
	if _, err := store.UpsertPocket(PocketInput{
		ID: pocketID,
		Organizer: &PocketOrganizer{
			Plugin:        &PluginReference{Source: plugin.ID(), Version: "^0.1.0"},
			Provider:      "terraform",
			Project:       "demo",
			CWD:           "infra/demo",
			Approval:      "automatic",
			Configuration: map[string]any{"provider": "cloudflare"},
		},
		Items: []PocketItemInput{{ID: "worker", Kind: PocketItemVirtualizer, DesiredStatus: string(StatusStopped)}},
	}); err != nil {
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
	view, ok := store.GetPocketView(pocketID)
	if !ok || view.OrganizerState.Status != StatusRunning || view.OrganizerState.NativeID != "workspace:demo" {
		t.Fatalf("unexpected organizer view: %+v", view)
	}
	if len(view.Loads) != 1 {
		t.Fatalf("expected only the Item Load, got %+v", view.Loads)
	}

	if err := supervisor.ReconcilePocket(context.Background(), pocketID); err != nil {
		t.Fatal(err)
	}
	view, _ = store.GetPocketView(pocketID)
	if got := plugin.operations; len(got) != 4 || got[3] != "observe" || view.OrganizerState.Observation.ReadyCount != 1 {
		t.Fatalf("expected observe after apply, got %v", got)
	}

	if _, err := store.UpsertPocket(PocketInput{ID: pocketID, Organizer: &PocketOrganizer{
		Plugin:        &PluginReference{Source: plugin.ID(), Version: "^0.1.0"},
		Provider:      "terraform",
		Project:       "demo",
		CWD:           "infra/demo",
		Approval:      "automatic",
		DesiredStatus: string(StatusStopped),
		Configuration: map[string]any{"provider": "cloudflare"},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := supervisor.ReconcilePocket(context.Background(), pocketID); err != nil {
		t.Fatal(err)
	}
	view, _ = store.GetPocketView(pocketID)
	if got := plugin.operations; len(got) != 5 || got[4] != "remove" || view.OrganizerState.Status != StatusStopped {
		t.Fatalf("expected organizer removal, operations=%v view=%+v", got, view.OrganizerState)
	}
}

func TestPocketOrganizerRequiresApprovalForApplyAndRemove(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &recordingRunner{})
	plugin := &recordingOrganizerPlugin{}
	supervisor.SetPlugin(plugin)
	pocketID := uuid.NewString()
	organizer := &PocketOrganizer{Plugin: &PluginReference{Source: plugin.ID()}, Provider: "terraform", CWD: "infra/demo"}
	if _, err := store.UpsertPocket(PocketInput{ID: pocketID, Organizer: organizer, Items: []PocketItemInput{{
		ID: "deferred-layer", Kind: PocketItemLayer, DesiredStatus: string(StatusRunning), Configuration: map[string]any{"command": "echo"},
	}}}); err != nil {
		t.Fatal(err)
	}
	if err := supervisor.ReconcilePocket(context.Background(), pocketID); err != nil {
		t.Fatal(err)
	}
	view, _ := store.GetPocketView(pocketID)
	if got := plugin.operations; len(got) != 2 || got[0] != "validate" || got[1] != "plan" || view.OrganizerState.Status != StatusApprovalRequired || view.OrganizerState.ApprovalAction != pluginprotocol.OperationApply || view.OrganizerState.ApprovalStatus != OrganizerApprovalPending {
		t.Fatalf("expected pending apply approval, operations=%v state=%+v", got, view.OrganizerState)
	}
	loadState, _ := store.Get(view.Loads[0].LoadID)
	if loadState.Status != StatusApprovalRequired {
		t.Fatalf("expected organizer to gate live load, got %+v", loadState)
	}
	server := NewServer(HostDesktop, NewCatalog(nil), store, supervisor)
	request := httptest.NewRequest(http.MethodPost, "/api/pockets/"+pocketID+"/organizer/approve", nil)
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatalf("expected organizer approval endpoint status 202, got %d: %s", response.Code, response.Body.String())
	}
	if err := supervisor.ReconcilePocket(context.Background(), pocketID); err != nil {
		t.Fatal(err)
	}
	view, _ = store.GetPocketView(pocketID)
	if got := plugin.operations; len(got) != 3 || got[2] != "apply" || view.OrganizerState.Status != StatusRunning {
		t.Fatalf("expected approved apply, operations=%v state=%+v", got, view.OrganizerState)
	}

	organizer.DesiredStatus = string(StatusStopped)
	if _, err := store.UpsertPocket(PocketInput{ID: pocketID, Organizer: organizer}); err != nil {
		t.Fatal(err)
	}
	if err := supervisor.ReconcilePocket(context.Background(), pocketID); err != nil {
		t.Fatal(err)
	}
	view, _ = store.GetPocketView(pocketID)
	if got := plugin.operations; len(got) != 3 || view.OrganizerState.ApprovalAction != pluginprotocol.OperationRemove || view.OrganizerState.ApprovalStatus != OrganizerApprovalPending {
		t.Fatalf("expected pending removal approval, operations=%v state=%+v", got, view.OrganizerState)
	}
	if _, err := store.DecidePocketOrganizerApproval(pocketID, view.OrganizerState.ApprovalID, true); err != nil {
		t.Fatal(err)
	}
	if err := supervisor.ReconcilePocket(context.Background(), pocketID); err != nil {
		t.Fatal(err)
	}
	view, _ = store.GetPocketView(pocketID)
	if got := plugin.operations; len(got) != 4 || got[3] != "remove" || view.OrganizerState.Status != StatusStopped {
		t.Fatalf("expected approved removal, operations=%v state=%+v", got, view.OrganizerState)
	}
}
