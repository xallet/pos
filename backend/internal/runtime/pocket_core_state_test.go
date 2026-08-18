package runtime

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/akive/xallet/backend/internal/pluginprotocol"
)

type recordingStorageProviderPlugin struct {
	status string
	calls  []PluginInvocation
}

func (p *recordingStorageProviderPlugin) ID() string { return "xallet.io/storage-provider" }

func (p *recordingStorageProviderPlugin) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: p.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Kinds:        []pluginprotocol.Kind{pluginprotocol.KindStorage},
		Capabilities: []string{string(pluginprotocol.CapabilityObserve)},
	}
}

func (p *recordingStorageProviderPlugin) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingStorageProviderPlugin) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingStorageProviderPlugin) Invoke(_ context.Context, invocation PluginInvocation) (pluginprotocol.Result, error) {
	p.calls = append(p.calls, invocation)
	return pluginprotocol.Result{Status: p.status, Message: "provider-private diagnostic", NativeID: "provider-private-native-id"}, nil
}

func TestPocketCoreStateReportsComputerLocalityWithoutPrivatePaths(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	pocket, err := store.UpsertPocket(PocketInput{ID: "54545454-5454-4545-8545-545454545454", Items: []PocketItemInput{
		{ID: "services", Kind: PocketItemNetwork, Scope: "xallet"},
		{ID: "data", Kind: PocketItemStorage},
	}})
	if err != nil {
		t.Fatal(err)
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	if err := supervisor.ReconcilePocket(context.Background(), pocket.PocketID); err != nil {
		t.Fatal(err)
	}
	updated, found := store.GetPocketRecord(pocket.PocketID)
	if !found || updated.Items[0].State == nil || updated.Items[1].State == nil {
		t.Fatalf("expected Core Item states, got %+v", updated)
	}
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	network, storage := updated.Items[0].State, updated.Items[1].State
	if network.ComputerNodeID != identity.NodeID || network.Scope != "xallet" || network.Driver != "" || network.Status != "ready" {
		t.Fatalf("unexpected XNI Core state: %+v", network)
	}
	if storage.ComputerNodeID != identity.NodeID || storage.Scope != "host" || storage.Driver != "xallet-local" || storage.Status != "ready" {
		t.Fatalf("unexpected XSI Core state: %+v", storage)
	}
}

func TestDisplayCoreStateFollowsObservedComputerFoundation(t *testing.T) {
	item := PocketItem{ID: "desktop", Kind: PocketItemDisplay, Placement: "host-x11"}
	blocked := pocketCoreItemState(item, "computer-1", pocketCoreComputerAvailability{InventoryAvailable: true}, time.Now().UTC())
	if blocked.Status != string(StatusBlocked) || blocked.Placement != "host-x11" {
		t.Fatalf("expected unavailable host display to block the Core: %+v", blocked)
	}
	ready := pocketCoreItemState(item, "computer-1", pocketCoreComputerAvailability{InventoryAvailable: true, Display: HostRuntimeDisplay{X11: HostRuntimeDisplayX11{Available: true}}}, time.Now().UTC())
	if ready.Status != "ready" || ready.ComputerNodeID != "computer-1" || ready.Placement != "host-x11" {
		t.Fatalf("expected available host display Core: %+v", ready)
	}
	oci := pocketCoreItemState(PocketItem{ID: "surface", Kind: PocketItemDisplay, Placement: "oci-wayland"}, "computer-1", pocketCoreComputerAvailability{InventoryAvailable: true, OCIAvailable: true}, time.Now().UTC())
	if oci.Status != "ready" || oci.Placement != "oci-wayland" {
		t.Fatalf("expected OCI display Core to require a healthy OCI runtime: %+v", oci)
	}
}

func TestEngineLocalCoreStateRequiresHealthyOCIRuntime(t *testing.T) {
	availability := pocketCoreComputerAvailability{ControlPlaneAvailable: true, InventoryAvailable: true}
	network := pocketCoreItemState(PocketItem{ID: "native", Kind: PocketItemNetwork, Scope: "engine-local"}, "computer-1", availability, time.Now().UTC())
	storage := pocketCoreItemState(PocketItem{ID: "volume", Kind: PocketItemStorage, Driver: "engine-local", Scope: "engine"}, "computer-1", availability, time.Now().UTC())
	if network.Status != string(StatusBlocked) || storage.Status != string(StatusBlocked) {
		t.Fatalf("engine-local foundations require a healthy OCI runtime: network=%+v storage=%+v", network, storage)
	}
	availability.OCIAvailable = true
	network = pocketCoreItemState(PocketItem{ID: "native", Kind: PocketItemNetwork, Scope: "engine-local"}, "computer-1", availability, time.Now().UTC())
	storage = pocketCoreItemState(PocketItem{ID: "volume", Kind: PocketItemStorage, Driver: "engine-local", Scope: "engine"}, "computer-1", availability, time.Now().UTC())
	if network.Status != "ready" || storage.Status != "ready" {
		t.Fatalf("healthy OCI runtime must resolve engine-local foundations: network=%+v storage=%+v", network, storage)
	}
}

func TestComputerCoreUsesSameOCIReadinessRuleAsPlacement(t *testing.T) {
	for _, engine := range []EngineInventory{
		{EngineID: EngineDocker, Available: true, Health: "healthy"},
		{EngineID: EngineDocker, Available: true, Health: "unknown"},
		{EngineID: EngineDocker, Available: true, Health: "degraded"},
		{EngineID: EngineDocker, Available: true},
		{EngineID: EngineDocker, Available: false, Health: "healthy"},
	} {
		inventory := HostRuntimeInventory{Engines: []EngineInventory{engine}}
		if got, want := computerHasReadyOCIRuntime(inventory), engineReadyForPlacement(engine); got != want {
			t.Fatalf("Computer Core OCI readiness diverged from placement for %+v: got=%t want=%t", engine, got, want)
		}
	}
}

func TestExternalStorageCoreBlocksUntilItsProviderBindingAdapterExists(t *testing.T) {
	state := pocketCoreItemState(PocketItem{ID: "shared", Kind: PocketItemStorage, Driver: "external", Scope: "provider", Provider: "s3"}, "computer-1", pocketCoreComputerAvailability{}, time.Now().UTC())
	if state.Status != string(StatusBlocked) || !strings.Contains(state.Message, "provider s3") {
		t.Fatalf("external storage must wait for its provider adapter: %+v", state)
	}
}

func TestExternalStorageCoreUsesTypedProviderReadinessWithoutLeakingProviderData(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	provider := &recordingStorageProviderPlugin{status: "ready"}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetPlugin(provider)
	pocket, err := store.UpsertPocket(PocketInput{ID: "58585858-5858-4585-8585-585858585858", Items: []PocketItemInput{{
		ID: "shared", Kind: PocketItemStorage, Class: "external", Driver: "external", Scope: "provider", Provider: "s3",
		Reference: "entity-storage/team-data", Access: "shared", Lifecycle: "retain",
		Plugin: &PluginReference{Source: provider.ID(), Version: "^0.1.0"},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := supervisor.ReconcilePocket(context.Background(), pocket.PocketID); err != nil {
		t.Fatal(err)
	}
	updated, found := store.GetPocketRecord(pocket.PocketID)
	if !found || updated.Items[0].State == nil || updated.Items[0].State.Status != "ready" || updated.Items[0].State.Message != "external XSI storage provider s3 binding is available" {
		t.Fatalf("expected observed external provider binding to become ready: %+v", updated)
	}
	if len(provider.calls) != 1 || provider.calls[0].Operation != pluginprotocol.OperationObserve || provider.calls[0].Kind != pluginprotocol.KindStorage || provider.calls[0].Load.ID != "storage:"+pocket.PocketID+":shared" {
		t.Fatalf("expected one typed storage observation, got %+v", provider.calls)
	}
	var intent externalStorageProviderIntent
	if err := json.Unmarshal(provider.calls[0].Intent, &intent); err != nil {
		t.Fatal(err)
	}
	if intent.PocketID != pocket.PocketID || intent.ItemID != "shared" || intent.Provider != "s3" || intent.Reference != "entity-storage/team-data" || intent.Access != "shared" || intent.Lifecycle != "retain" {
		t.Fatalf("unexpected privacy-safe storage intent: %+v", intent)
	}

	provider.status = "unavailable"
	if err := supervisor.ReconcilePocket(context.Background(), pocket.PocketID); err != nil {
		t.Fatal(err)
	}
	updated, _ = store.GetPocketRecord(pocket.PocketID)
	if updated.Items[0].State == nil || updated.Items[0].State.Status != string(StatusBlocked) || updated.Items[0].State.Message != "external XSI storage provider s3 is unavailable" || strings.Contains(updated.Items[0].State.Message, "private") {
		t.Fatalf("unavailable provider must block without leaking its diagnostics: %+v", updated.Items[0].State)
	}
}

func TestSetPluginWakesReconciliationForPreviouslyBlockedProviderItems(t *testing.T) {
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, NewStore(HostDesktop, NewCatalog(nil)), &fakeRunner{})
	supervisor.SetPlugin(&recordingStorageProviderPlugin{status: "ready"})
	select {
	case <-supervisor.reconcileWake:
		// Expected: provider installation can immediately unblock dependent work.
	default:
		t.Fatal("plugin registration must wake Pocket reconciliation")
	}
}

func TestStaleComputerCoreDiagnosticsNameTheInventoryCondition(t *testing.T) {
	availability := pocketCoreComputerAvailability{ControlPlaneAvailable: true, InventoryStale: true}
	network := pocketCoreItemState(PocketItem{ID: "native", Kind: PocketItemNetwork, Scope: "engine-local"}, "computer-1", availability, time.Now().UTC())
	storage := pocketCoreItemState(PocketItem{ID: "volume", Kind: PocketItemStorage, Driver: "engine-local", Scope: "engine"}, "computer-1", availability, time.Now().UTC())
	display := pocketCoreItemState(PocketItem{ID: "surface", Kind: PocketItemDisplay, Placement: "oci-x11"}, "computer-1", availability, time.Now().UTC())
	for _, state := range []PocketItemState{network, storage, display} {
		if state.Status != string(StatusBlocked) || !strings.Contains(state.Message, "Computer inventory is stale") {
			t.Fatalf("expected stale-inventory diagnostic, got %+v", state)
		}
	}
}

func TestReconcilePocketBlocksNativeCoreWhenMonitoredComputerOCIRuntimeIsUnhealthy(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-1", DisplayName: "Entity"}); err != nil {
		t.Fatal(err)
	}
	if _, err := control.PublishLocalRuntimeInventory([]EngineInventory{{EngineID: EnginePodman, Available: true, Health: "degraded"}}); err != nil {
		t.Fatal(err)
	}
	pocket, err := store.UpsertPocket(PocketInput{ID: "56565656-5656-4565-8565-565656565656", Items: []PocketItemInput{{ID: "native", Kind: PocketItemNetwork}}})
	if err != nil {
		t.Fatal(err)
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	if err := supervisor.ReconcilePocket(context.Background(), pocket.PocketID); err != nil {
		t.Fatal(err)
	}
	updated, found := store.GetPocketRecord(pocket.PocketID)
	if !found || updated.Items[0].State == nil || updated.Items[0].State.Status != string(StatusBlocked) {
		t.Fatalf("native network must be blocked by unhealthy OCI Computer runtime: %+v", updated)
	}
}

func TestReconcilePocketBlocksRuntimeCoreWhenComputerInventoryIsStale(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-1", DisplayName: "Entity"}); err != nil {
		t.Fatal(err)
	}
	inventory, err := control.PublishLocalRuntimeInventory([]EngineInventory{{EngineID: EnginePodman, Available: true, Health: "healthy"}})
	if err != nil {
		t.Fatal(err)
	}
	inventory.ObservedAt = time.Now().UTC().Add(-runtimeInventoryFreshness - time.Second)
	if err := control.applyHostRuntimeInventory(inventory); err != nil {
		t.Fatal(err)
	}
	pocket, err := store.UpsertPocket(PocketInput{ID: "57575757-5757-4575-8575-575757575757", Items: []PocketItemInput{
		{ID: "native", Kind: PocketItemNetwork},
		{ID: "surface", Kind: PocketItemDisplay, Placement: "oci-wayland"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	if err := supervisor.ReconcilePocket(context.Background(), pocket.PocketID); err != nil {
		t.Fatal(err)
	}
	updated, found := store.GetPocketRecord(pocket.PocketID)
	if !found || updated.Items[0].State == nil || updated.Items[0].State.Status != string(StatusBlocked) || updated.Items[1].State == nil || updated.Items[1].State.Status != string(StatusBlocked) {
		t.Fatalf("stale Computer inventory must block runtime-backed Cores: %+v", updated)
	}
}

func TestPocketItemCoreUsesReadyBlocksOnlyTheConsumer(t *testing.T) {
	pocket := PocketRecord{Items: []PocketItem{
		{ID: "desktop", Kind: PocketItemDisplay, State: &PocketItemState{Status: string(StatusBlocked), Message: "no local X11 display"}},
		{ID: "interactive", Kind: PocketItemContainer, Uses: PocketItemUses{Display: "desktop"}},
		{ID: "worker", Kind: PocketItemContainer},
	}}
	if ready, message := pocketItemCoreUsesReady(pocket, pocket.Items[1]); ready || message == "" {
		t.Fatalf("display consumer must be blocked: ready=%t message=%q", ready, message)
	}
	if ready, message := pocketItemCoreUsesReady(pocket, pocket.Items[2]); !ready || message != "" {
		t.Fatalf("unrelated worker must not be blocked by display: ready=%t message=%q", ready, message)
	}
}
