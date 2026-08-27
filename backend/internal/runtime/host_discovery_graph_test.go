package runtime

import (
	"testing"
	"time"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestObserveLocalRuntimeWorkersProjectsOnlyManagedDirectProcesses(t *testing.T) {
	now := time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC)
	manifest := Manifest{
		ID: "load-agent", ServiceID: "personal-agent", Name: "Personal Agent",
		Capabilities: []string{"agent.monitor"}, Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true}},
	}
	store := NewStore(HostDesktop, NewCatalog([]Manifest{manifest}))
	store.SetProcessStarted(manifest.ID, 4242, "private-process-identity", []string{"/private/path/agent", "--secret"})

	packages, workers, relations := observeLocalRuntimeWorkers(store, "main node", now)
	workerPackageID := "package:worker/process/personal-agent"
	workerID := "worker:process/load-agent"

	if !hasRuntimePackage(packages, localRuntimePackageID, PackageRoleOrganizer) || !hasRuntimePackage(packages, workerPackageID, PackageRoleWorker) {
		t.Fatalf("managed runtime Packages were not projected: %+v", packages)
	}
	worker, found := runtimeWorkerByID(workers, workerID)
	if !found || worker.PackageID != workerPackageID || worker.Status != string(StatusRunning) {
		t.Fatalf("managed direct process was not projected as a Worker: %+v", workers)
	}
	if worker.PID != 0 {
		t.Fatalf("host-private PID entered the Computer graph: %+v", worker)
	}
	if !hasRuntimeRelation(relations, localRuntimePackageID, workerPackageID, "observes") || !hasRuntimeRelation(relations, workerPackageID, workerID, "creates") {
		t.Fatalf("direct Worker relationships are incomplete: %+v", relations)
	}
	for _, pkg := range packages {
		if pkg.ID == workerPackageID && (!testStringPresent(pkg.Capabilities, "process.direct") || !testStringPresent(pkg.Capabilities, "agent.monitor")) {
			t.Fatalf("registry capabilities were not attached to managed Worker Package: %+v", pkg)
		}
	}
}

func TestWorkerBuilderPackageRelationsFollowPortableCapabilities(t *testing.T) {
	now := time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC)
	relations := workerBuilderPackageRelations([]HostRuntimePackage{
		{ID: "package:toolchain/python", Roles: []PackageRole{PackageRoleBuilder}, Version: "Python 3.12.4", Capabilities: []string{"runtime.python"}},
		{ID: "package:worker/process/agent", Roles: []PackageRole{PackageRoleWorker}, Capabilities: []string{"runtime.python>=3.12", "agent.monitor"}},
	}, []HostRuntimeWorker{{ID: "worker:process/agent", PackageID: "package:worker/process/agent"}}, now)
	if !hasRuntimeRelation(relations, "package:toolchain/python", "package:worker/process/agent", "hosts") {
		t.Fatalf("Builder dependency was not projected into the graph: %+v", relations)
	}
	if err := validateRuntimeSoftwareGraph(HostRuntimeInventory{
		Packages: []HostRuntimePackage{
			{ID: "package:toolchain/python", Roles: []PackageRole{PackageRoleBuilder}, Version: "Python 3.12.4"},
			{ID: "package:worker/process/agent", Roles: []PackageRole{PackageRoleWorker}, Capabilities: []string{"runtime.python>=3.12"}},
		}, Relations: relations,
	}); err != nil {
		t.Fatalf("Builder-to-Worker graph is invalid: %v", err)
	}
}

func TestWorkerBuilderPackageRelationsPreferPersistedSelection(t *testing.T) {
	now := time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC)
	relations := workerBuilderPackageRelations([]HostRuntimePackage{
		{ID: "package:toolchain/python-a", Roles: []PackageRole{PackageRoleBuilder}, Version: "Python 3.12.4", Capabilities: []string{"runtime.python"}},
		{ID: "package:toolchain/python-b", Roles: []PackageRole{PackageRoleBuilder}, Version: "Python 3.12.5", Capabilities: []string{"runtime.python"}},
		{ID: "package:worker/process/agent", Roles: []PackageRole{PackageRoleWorker}, Capabilities: []string{"runtime.python>=3.12", "agent.monitor"}},
	}, []HostRuntimeWorker{{ID: "worker:process/agent", PackageID: "package:worker/process/agent", BuilderPackageID: "package:toolchain/python-b"}}, now)
	if !hasRuntimeRelation(relations, "package:toolchain/python-b", "package:worker/process/agent", "hosts") {
		t.Fatalf("persisted Builder selection was not projected: %+v", relations)
	}
	if hasRuntimeRelation(relations, "package:toolchain/python-a", "package:worker/process/agent", "hosts") {
		t.Fatalf("unselected Builder was projected as hosting the Worker: %+v", relations)
	}
}

func TestManagedContainerUsesRegistryBackedWorkerPackage(t *testing.T) {
	now := time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC)
	manifest := Manifest{ID: "load-api", ServiceID: "notes-api", Name: "Notes API", Capabilities: []string{"notes.read"}}
	store := NewStore(HostDesktop, NewCatalog([]Manifest{manifest}))
	store.pocketRuntimes["notes"] = PocketRuntimeRecord{ID: "notes", Loads: []Load{{
		LoadID: "load-api", ServiceID: "notes-api", EngineID: EngineDocker, EngineNativeID: "native-123",
	}}}

	known := knownManagedContainerRuntimes(store)
	managed := known[EngineDocker]["native-123"]
	if managed.LoadID != "load-api" || managed.ServiceID != "notes-api" {
		t.Fatalf("managed Container lost its Load identity: %+v", managed)
	}
	pkg := observedContainerWorkerPackage(store, "container:xallet/docker/hash", ociPackageID(EngineDocker), EngineDocker, "managed", managed, now)
	if pkg.ID != "package:worker/service/notes-api" || pkg.Name != "Notes API" || pkg.SourceKind != "service" || !testStringPresent(pkg.Capabilities, "notes.read") {
		t.Fatalf("managed Container did not resolve to its registry Worker Package: %+v", pkg)
	}

	external := observedContainerWorkerPackage(store, "container:observed/docker/hash", ociPackageID(EngineDocker), EngineDocker, "observed", managedContainerRuntime{}, now)
	if external.ID != "package:worker/observed/docker/hash" || external.Name != "Container Worker" || external.SourceKind != "image" {
		t.Fatalf("external Container must remain anonymous and image-backed: %+v", external)
	}
}

func TestContainerObservationRefreshDropsTransientGraphState(t *testing.T) {
	workers := []HostRuntimeWorker{
		{ID: "worker:process/direct"},
		{ID: "worker:xallet/docker/stale", ContainerID: "container:xallet/docker/stale"},
	}
	if retained := retainDirectWorkers(workers); len(retained) != 1 || retained[0].ID != "worker:process/direct" {
		t.Fatalf("Container Worker survived a fresh observation: %+v", retained)
	}
	packages := []HostRuntimePackage{
		{ID: "package:worker/process/direct"},
		{ID: "package:worker:unrelated"},
		{ID: "package:worker/xallet/docker/stale"},
		{ID: "package:worker/observed/docker/stale"},
	}
	retainedPackages := retainNonContainerWorkerPackages(packages)
	if len(retainedPackages) != 2 {
		t.Fatalf("transient Container Packages survived a fresh observation: %+v", retainedPackages)
	}
	relations := []HostRuntimeRelation{
		{From: localRuntimePackageID, To: "package:worker/process/direct", Kind: "observes"},
		{From: "container:xallet/docker/stale", To: "worker:xallet/docker/stale", Kind: "contains"},
	}
	retainedRelations := retainNonContainerObservationRelations(relations)
	if len(retainedRelations) != 1 || retainedRelations[0].Kind != "observes" {
		t.Fatalf("transient Container relations survived a fresh observation: %+v", retainedRelations)
	}
}

func TestVirtualizerProviderCapabilitiesDescribeProviderDepth(t *testing.T) {
	tests := map[string][]string{
		string(HypervisorVirtualization): {"virtualization.apple", "display.native"},
		string(HypervisorQEMU):           {"virtualization.qemu", "display.vnc"},
		string(HypervisorLima):           {"virtualization.lima", "storage.mount"},
		string(HypervisorUTM):            {"virtualization.utm", "virtualization.snapshot"},
		"orbstack":                       {"virtualization.orbstack", "oci.containers"},
		"wsl":                            {"virtualization.wsl", "virtualization.linux"},
	}
	for provider, expected := range tests {
		capabilities := virtualizerProviderCapabilities(provider)
		for _, capability := range expected {
			if !testStringPresent(capabilities, capability) {
				t.Fatalf("provider %s is missing capability %s: %v", provider, capability, capabilities)
			}
		}
	}
}

func TestBrowserApplicationExposesManagerToBuilderRelationship(t *testing.T) {
	now := time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC)
	managerID := "package:manager/browser/google-chrome"
	packages, relations := runtimePackagesFromObservation(pluginprotocol.Observation{
		Packages: []pluginprotocol.PackageObservation{
			{ID: managerID, Name: "Google Chrome", Kind: "browser", SourceKind: "browser", Roles: []string{"manager"}, Status: "available"},
			{ID: "package:builder/browser-engine/google-chrome", Name: "Chromium Web Engine", Kind: "browser-engine", SourceKind: "browser-engine", Roles: []string{"builder"}, Status: "available", Capabilities: []string{"runtime.v8", "runtime.web"}},
		},
		Relations: []pluginprotocol.PackageRelationObservation{{From: managerID, To: "package:builder/browser-engine/google-chrome", Kind: "hosts"}},
	}, now, "xallet.io/package-observer", PackageRoleOrganizer)
	if !hasRuntimePackage(packages, managerID, PackageRoleManager) {
		t.Fatalf("browser Manager was not translated: %+v", packages)
	}
	builderID := "package:builder/browser-engine/google-chrome"
	if !hasRuntimePackage(packages, builderID, PackageRoleBuilder) || len(packages) != 2 {
		t.Fatalf("browser engine was not translated as a Builder Package: %+v", packages)
	}
	var builder HostRuntimePackage
	for _, candidate := range packages {
		if candidate.ID == builderID {
			builder = candidate
			break
		}
	}
	if builder.ID == "" || !testStringPresent(builder.Capabilities, "runtime.v8") || !testStringPresent(builder.Capabilities, "runtime.web") {
		t.Fatalf("browser Builder capabilities are incomplete: %+v", builder)
	}
	if !hasRuntimeRelation(relations, managerID, builderID, "hosts") {
		t.Fatalf("browser Manager does not host its Builder: %+v", relations)
	}
	if err := validateRuntimeSoftwareGraph(HostRuntimeInventory{Packages: packages, Relations: relations}); err != nil {
		t.Fatalf("browser application graph is invalid: %v", err)
	}
}

func hasRuntimePackage(packages []HostRuntimePackage, id string, role PackageRole) bool {
	for _, pkg := range packages {
		if pkg.ID == id && packageHasRole(pkg, role) {
			return true
		}
	}
	return false
}

func runtimeWorkerByID(workers []HostRuntimeWorker, id string) (HostRuntimeWorker, bool) {
	for _, worker := range workers {
		if worker.ID == id {
			return worker, true
		}
	}
	return HostRuntimeWorker{}, false
}

func hasRuntimeRelation(relations []HostRuntimeRelation, from, to, kind string) bool {
	for _, relation := range relations {
		if relation.From == from && relation.To == to && relation.Kind == kind {
			return true
		}
	}
	return false
}

func testStringPresent(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}
