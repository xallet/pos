package runtime

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	activationprotocol "github.com/akive/xallet/backend/protocol/activation"
	hostprotocol "github.com/akive/xallet/backend/protocol/host"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type recordingActivationPackage struct {
	id       string
	runtime  EngineID
	priority int
	ready    bool
	applies  []PluginInvocation
}

func (p *recordingActivationPackage) ID() string { return p.id }

func (p *recordingActivationPackage) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: p.id, Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []string{"manager"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindManager},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation, pluginprotocol.SurfaceReconciliation, pluginprotocol.SurfaceAction},
		Capabilities: []string{pluginprotocol.CapabilityObserve, pluginprotocol.CapabilityPlan, pluginprotocol.CapabilityApply, pluginprotocol.CapabilityHealth},
		Provides:     []string{"package.activation", "runtime.oci", "runtime.oci." + string(p.runtime)}, Permissions: []string{"process"},
	}
}

func (p *recordingActivationPackage) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingActivationPackage) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingActivationPackage) Invoke(_ context.Context, invocation PluginInvocation) (pluginprotocol.Result, error) {
	var input activationprotocol.Request
	if err := json.Unmarshal(invocation.Intent, &input); err != nil {
		return pluginprotocol.Result{}, err
	}
	observation := activationprotocol.Observation{
		ProviderID: p.id, RuntimeID: string(p.runtime), Priority: p.priority,
		Installed: true, Ready: p.ready, Status: activationprotocol.StatusInstalled,
		Capabilities: []string{"runtime.oci", "runtime.oci." + string(p.runtime)},
	}
	if p.ready {
		observation.Status = activationprotocol.StatusReady
	}
	response := activationprotocol.Response{Protocol: activationprotocol.Version, RequestID: input.RequestID, Observation: observation}
	if input.Operation == activationprotocol.OperationPlan {
		response.Plan = &activationprotocol.Plan{
			ProviderID: p.id, RuntimeID: string(p.runtime), Capability: input.Capability,
			Process: hostprotocol.ProcessIntent{Command: "/usr/bin/open", Args: []string{"-gj", "-a", "Test Runtime"}},
		}
	}
	if input.Operation == activationprotocol.OperationActivate {
		p.applies = append(p.applies, invocation)
		p.ready = true
		response.Observation.Ready = true
		response.Observation.Status = activationprotocol.StatusReady
		response.Observation.Message = "provider runtime service is ready"
	}
	payload, err := json.Marshal(response)
	return pluginprotocol.Result{Status: string(response.Observation.Status), Payload: payload}, err
}

func activationManifest(pkg *recordingActivationPackage) PluginManifest {
	return PluginManifest{
		ID: pkg.id, Name: pkg.id, Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleManager}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindManager},
		Provides: []string{"package.activation", "runtime.oci", "runtime.oci." + string(pkg.runtime)},
	}
}

func TestPackageActivationProvidersPreferReadyThenPriority(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	low := &recordingActivationPackage{id: "xallet.io/low", runtime: EngineDocker, priority: 10}
	high := &recordingActivationPackage{id: "xallet.io/high", runtime: EngineDocker, priority: 30}
	ready := &recordingActivationPackage{id: "xallet.io/ready", runtime: EngineDocker, priority: 1, ready: true}
	for _, pkg := range []*recordingActivationPackage{low, high, ready} {
		supervisor.SetPlugin(pkg)
		supervisor.activePluginManifests[pkg.id] = activationManifest(pkg)
	}
	providers := supervisor.packageActivationProviders(context.Background(), "node-1", EngineDocker, "pocket-1", "item-1")
	if len(providers) != 3 || providers[0].manifest.ID != ready.id || providers[1].manifest.ID != high.id {
		t.Fatalf("unexpected provider order: %+v", providers)
	}
}

func TestPocketRuntimeActivationPersistsApprovalThenUsesHostBroker(t *testing.T) {
	store := newHostPolicyTestStore(t)
	if _, err := store.ControlPlane().PutEntity(EntityInput{ID: "entity-activation", DisplayName: "Activation"}); err != nil {
		t.Fatal(err)
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	// The activation decision under test must not depend on whether the
	// developer's Docker/Podman service happens to be running.
	supervisor.SetOCIPackageFallback(false)
	provider := &recordingActivationPackage{id: "xallet.io/test-docker", runtime: EngineDocker, priority: 20}
	broker := &recordingHostBrokerPackage{allowed: true}
	supervisor.SetPlugin(provider)
	supervisor.SetPlugin(broker)
	supervisor.activePluginManifests[provider.id] = activationManifest(provider)
	supervisor.activePluginManifests[broker.ID()] = PluginManifest{
		ID: broker.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleOrganizer}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Provides: []string{"host.capability.enforce", string(hostprotocol.CapabilityProcessSpawn)},
	}
	pocket := PocketRecord{PocketID: "pocket-activation", Items: []PocketItem{{ID: "worker", Kind: PocketItemContainer}}}
	spec := PocketSpec{Name: pocket.PocketID, Items: map[string]PocketItem{
		"worker": {ID: "worker", Kind: PocketItemContainer, Image: "example.test/worker:1", Extension: PocketItemExtension{Engine: EnginePlacement{Pin: EngineDocker}}},
	}}

	pending := supervisor.ensurePocketContainerRuntimeReady(context.Background(), pocket, spec)
	if !pending.RequiresApproval || len(provider.applies) != 0 {
		t.Fatalf("activation was not held for approval: %+v applies=%d", pending, len(provider.applies))
	}
	operations, err := store.ControlPlane().ListOperations(10)
	if err != nil || len(operations) != 1 || operations[0].Status != OperationRequiresApproval || operations[0].Kind != "package.activation" {
		t.Fatalf("approval Operation was not persisted: operations=%+v err=%v", operations, err)
	}

	pocket.Items[0].Approval = "approval:activation"
	activated := supervisor.ensurePocketContainerRuntimeReady(context.Background(), pocket, spec)
	if !activated.Ready || len(provider.applies) != 1 || len(broker.requests) != 1 {
		t.Fatalf("approved activation did not cross Host broker: result=%+v applies=%d broker=%d", activated, len(provider.applies), len(broker.requests))
	}
	invocation := provider.applies[0]
	if invocation.Authorization == nil || len(invocation.HostDecisions) != 1 || invocation.HostDecisions[0].Permit == nil {
		t.Fatalf("activation Package did not receive authorization and permit: %+v", invocation)
	}
	operations, err = store.ControlPlane().ListOperations(10)
	if err != nil || len(operations) != 1 || operations[0].Status != OperationCompleted {
		t.Fatalf("activation Operation did not complete: operations=%+v err=%v", operations, err)
	}
}

func TestMissingPocketEngineUsesPinBeforeDefaults(t *testing.T) {
	spec := PocketSpec{Name: "pin", Items: map[string]PocketItem{
		"worker": {ID: "worker", Extension: PocketItemExtension{Engine: EnginePlacement{Pin: EnginePodman}}},
	}}
	engine, item, needed := missingPocketEngine(spec, []PocketItem{{ID: "worker"}}, nil)
	if !needed || engine != EnginePodman || item.ID != "worker" {
		t.Fatalf("unexpected missing engine result: %s %+v %v", engine, item, needed)
	}
}

func TestActivationCandidatesFallBackFromDockerToInstalledPodman(t *testing.T) {
	spec := PocketSpec{Name: "fallback", Items: map[string]PocketItem{
		"worker": {ID: "worker", Extension: PocketItemExtension{}},
	}}
	candidates := pocketActivationEngineCandidates(spec, "worker", EngineDocker)
	if len(candidates) < 2 || candidates[0] != EngineDocker || candidates[1] != EnginePodman {
		t.Fatalf("unexpected activation fallback order: %v", candidates)
	}
}

func TestRegistryActivationManagersShareDeclarativeDriver(t *testing.T) {
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry: %v", err)
	}
	wanted := map[string]bool{
		"xallet.io/orbstack-runtime-manager":       false,
		"xallet.io/docker-desktop-runtime-manager": false,
		"xallet.io/podman-machine-runtime-manager": false,
	}
	for _, manifest := range catalog.PluginEntries() {
		if _, tracked := wanted[manifest.ID]; !tracked {
			continue
		}
		wanted[manifest.ID] = true
		if manifest.Driver != "xallet.io/environment-activator" || manifest.Executable != "dist/packages/xallet-package-environment-activator" {
			t.Fatalf("activation Package %s does not share the declarative driver: %+v", manifest.ID, manifest)
		}
		if !manifestProvides(manifest, "package.activation") || !packageRolePresent(manifest.EffectiveRoles(), PackageRoleManager) || !packageRolePresent(manifest.EffectiveRoles(), PackageRoleOrganizer) {
			t.Fatalf("activation Package %s has an invalid public role/capability projection: %+v", manifest.ID, manifest)
		}
	}
	for id, found := range wanted {
		if !found {
			t.Fatalf("registry activation Package %s was not loaded", id)
		}
	}
}
