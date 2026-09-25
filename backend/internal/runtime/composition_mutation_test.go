package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestRuntimeCompositionPersistsAcrossRestart(t *testing.T) {
	root := t.TempDir()
	statePath := filepath.Join(root, ".xallet", "state.json")
	first, err := NewStoreWithBackend(HostDesktop, NewCatalog(nil), statePath, StateBackendFS)
	if err != nil {
		t.Fatal(err)
	}
	accepted, err := first.SetDesiredRuntimeComposition(RuntimeComposition{
		APIVersion: "xallet.io/v1", Kind: "RuntimeComposition", ID: "minimal",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if accepted.Revision != 1 {
		t.Fatalf("expected first composition revision, got %+v", accepted)
	}
	if err := first.ControlPlane().Close(); err != nil {
		t.Fatal(err)
	}

	restored, err := NewStoreWithBackend(HostDesktop, NewCatalog(nil), statePath, StateBackendFS)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = restored.ControlPlane().Close() })
	composition, found := restored.DesiredRuntimeComposition()
	if !found || composition.ID != "minimal" || !composition.Configured || composition.Revision != 1 {
		t.Fatalf("persisted composition was not restored: found=%v value=%+v", found, composition)
	}
}

func TestRuntimeCompositionMutationRejectsStaleRevision(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	if _, err := store.SetDesiredRuntimeComposition(RuntimeComposition{ID: "one"}, nil); err != nil {
		t.Fatal(err)
	}
	_, err := store.SetDesiredRuntimeComposition(RuntimeComposition{ID: "two"}, uint64Pointer(0))
	if !errors.Is(err, ErrRuntimeCompositionConflict) {
		t.Fatalf("expected stale revision conflict, got %v", err)
	}
	composition, _ := store.DesiredRuntimeComposition()
	if composition.ID != "one" || composition.Revision != 1 {
		t.Fatalf("stale mutation changed desired composition: %+v", composition)
	}
}

func TestPackageCompositionChangeQuarantinesAndResumesWorkerWithoutReplacingIdentity(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	load := Manifest{
		ID: "load-worker", ServiceID: "worker-service", WorkerID: "worker:stable",
		Hosts: map[HostKind]HostTarget{HostDesktop: {
			Enabled: true,
			Driver:  &Driver{Kind: DriverProcess, Package: "xallet.io/script-runner", PluginVersion: "0.1.0"},
		}},
	}
	if _, err := store.RegisterRuntimeManifest(load); err != nil {
		t.Fatal(err)
	}
	store.SetDesiredStatus(load.ID, StatusRunning)
	store.SetStatus(load.ID, StatusRunning, "Worker is running")

	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	worker := &recordingWorkerPackage{}
	supervisor.SetPlugin(worker)
	manifest := PluginManifest{
		ID: "xallet.io/script-runner", Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleWorker}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindWorker},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityRemove},
	}
	supervisor.activePluginManifests = map[string]PluginManifest{manifest.ID: manifest}

	if err := supervisor.ApplyPluginComposition(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	state, _ := store.Get(load.ID)
	if !state.Reconcile.Quarantined || state.Status != StatusFailed || state.DesiredStatus != StatusRunning {
		t.Fatalf("removed Worker Package did not preserve desired state while quarantining: %+v", state)
	}
	if len(worker.invocations) != 1 || worker.invocations[0].Operation != pluginprotocol.OperationRemove {
		t.Fatalf("expected the old Package to receive one remove operation, got %+v", worker.invocations)
	}

	replacement := &recordingWorkerPackage{}
	supervisor.SetPlugin(replacement)
	if err := supervisor.ApplyPluginComposition(context.Background(), []PluginManifest{manifest}); err != nil {
		t.Fatal(err)
	}
	state, _ = store.Get(load.ID)
	if state.Reconcile.Quarantined || state.DesiredStatus != StatusRunning {
		t.Fatalf("reselected Worker Package did not resume desired state: %+v", state)
	}
	if got := store.WorkerIDForLoad(load.ID); got != load.WorkerID {
		t.Fatalf("Worker identity changed across Package composition changes: got %q want %q", got, load.WorkerID)
	}
}

func TestInvalidPackageCompositionDoesNotStopCurrentPackage(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	current := &recordingLifecyclePackage{IDValue: "xallet.io/current"}
	supervisor.SetPlugin(current)
	active := PluginManifest{
		ID: current.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleOrganizer}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Capabilities: []string{pluginprotocol.CapabilityHealth},
	}
	supervisor.activePluginManifests = map[string]PluginManifest{active.ID: active}

	err := supervisor.ApplyPluginComposition(context.Background(), []PluginManifest{{
		ID: "xallet.io/replacement", Version: "0.1.0", Protocol: pluginprotocol.Version,
		Transport: "unsupported-transport",
	}})
	if err == nil || !strings.Contains(err.Error(), "unsupported transport") {
		t.Fatalf("expected invalid transport rejection, got %v", err)
	}
	if current.stopCall != 0 {
		t.Fatalf("invalid composition stopped the current Package: stopCalls=%d", current.stopCall)
	}
	selected := supervisor.ActivePluginManifests()
	if len(selected) != 1 || selected[0].ID != active.ID {
		t.Fatalf("invalid composition changed active Packages: %+v", selected)
	}
}

func TestRegistryCompositionUpdateCreatesOperationAndAudit(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-composition", DisplayName: "Composition"}); err != nil {
		t.Fatal(err)
	}
	server := newLegacyInterfaceTestServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(t.TempDir(), HostDesktop, store, nil))
	body, err := json.Marshal(RuntimeCompositionMutation{Composition: RuntimeComposition{
		APIVersion: "xallet.io/v1", Kind: "RuntimeComposition", ID: "minimal",
	}})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPut, "/api/registry/composition", bytes.NewReader(body))
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("composition update failed with %d: %s", response.Code, response.Body.String())
	}
	var payload struct {
		Operation Operation          `json:"operation"`
		Value     RuntimeComposition `json:"composition"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Operation.Status != OperationCompleted || payload.Value.ID != "minimal" || payload.Value.Revision != 1 {
		t.Fatalf("unexpected composition operation response: %+v", payload)
	}
	audit, err := control.ListAudit()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, entry := range audit {
		if entry.Kind == "RUNTIME_COMPOSITION_UPDATED" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("composition update was not audited: %+v", audit)
	}
}

func uint64Pointer(value uint64) *uint64 { return &value }
