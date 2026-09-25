package runtime

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
	packageprotocol "github.com/akive/xallet/backend/protocol"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestPlanWorkerLoadPlacementResolvesObservedPackageOnComputer(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-worker", DisplayName: "Worker Entity"}); err != nil {
		t.Fatal(err)
	}
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	control.now = func() time.Time { return now }
	for _, input := range []NodeRecordInput{
		{NodeID: identity.NodeID, EntityID: "entity-worker", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: identity.PublicKey, TrustLevel: NodeTrustTrusted, LastSeen: now},
		{NodeID: "worker-computer", EntityID: "entity-worker", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", PublicKey: newTestNodeKey(t).publicKey, TrustLevel: NodeTrustTrusted, LastSeen: now},
	} {
		if _, err := store.UpsertNode(input); err != nil {
			t.Fatal(err)
		}
	}
	workerPackageID := "xallet.io/script-runner"
	for _, inventory := range []HostRuntimeInventory{
		{NodeID: identity.NodeID, EntityID: "entity-worker", ObservedAt: now, Packages: []HostRuntimePackage{{ID: workerPackageID, Version: "0.1.0", Roles: []PackageRole{PackageRoleWorker}, SourceKind: "composition", Capabilities: []string{"apply"}, Status: "active", ObservedAt: now}}},
		{NodeID: "worker-computer", EntityID: "entity-worker", ObservedAt: now, Packages: []HostRuntimePackage{
			{ID: workerPackageID, Version: "0.1.0", Roles: []PackageRole{PackageRoleWorker}, SourceKind: "composition", Capabilities: []string{"worker.apply"}, Status: "active", ObservedAt: now},
			{ID: "package:toolchain/python", Version: "Python 3.12.4", Roles: []PackageRole{PackageRoleBuilder}, SourceKind: "toolchain", Capabilities: []string{"runtime.python"}, Status: "available", ObservedAt: now},
		}},
	} {
		if err := control.applyHostRuntimeInventory(inventory); err != nil {
			t.Fatal(err)
		}
	}
	load := Manifest{ID: "67676767-6767-4676-8676-676767676767", ServiceID: "scripted-worker", Capabilities: []string{"runtime.python"}, Hosts: map[HostKind]HostTarget{
		HostDesktop: {Enabled: true, Driver: &Driver{Kind: DriverProcess, Package: workerPackageID, PluginVersion: "0.1.0"}},
	}}
	driver := load.Hosts[HostDesktop].Driver
	assessment, err := control.AssessLoadPlacement(load, driver, LoadPlacementInput{PreferredNodeID: "worker-computer"})
	if err != nil {
		t.Fatal(err)
	}
	if assessment.Selected == nil || assessment.Selected.ComputerNodeID != "worker-computer" || assessment.Selected.PackageID != workerPackageID || assessment.Selected.BuilderPackageID != "package:toolchain/python" || assessment.Selected.EngineID != "" {
		t.Fatalf("expected direct Worker Package placement: %+v", assessment)
	}
	if assessment.Resolution.Status != packagekernel.ResolutionResolved || assessment.Resolution.Request.Capability != workerPlacementCapability || assessment.Resolution.SelectedPackageID != workerPackageID || assessment.Resolution.SelectedNodeID != "worker-computer" {
		t.Fatalf("Worker placement must resolve worker.apply through the kernel: %+v", assessment.Resolution)
	}
	if !resolutionTrailHasStep(assessment.Resolution, packagekernel.ResolutionStepBuilder, "package:toolchain/python") {
		t.Fatalf("Worker placement must retain its selected Builder in the kernel trail: %+v", assessment.Resolution)
	}
	placement, err := control.PlanLoadPlacement(load, driver, LoadPlacementInput{PreferredNodeID: "worker-computer"})
	if err != nil {
		t.Fatal(err)
	}
	if placement.TargetNodeID != "worker-computer" || placement.PackageID != workerPackageID || placement.EngineID != "" {
		t.Fatalf("unexpected durable Worker placement: %+v", placement)
	}
	persisted, err := control.GetLoadPlacement(load.ID)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.PackageID != workerPackageID || persisted.EngineID != "" {
		t.Fatalf("durable placement lost Worker Package identity: %+v", persisted)
	}
}

func TestAssessWorkerLoadPlacementExplainsMissingBuilder(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-worker-builder", DisplayName: "Worker Builder"}); err != nil {
		t.Fatal(err)
	}
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	control.now = func() time.Time { return now }
	if _, err := store.UpsertNode(NodeRecordInput{NodeID: identity.NodeID, EntityID: "entity-worker-builder", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: identity.PublicKey, TrustLevel: NodeTrustTrusted, LastSeen: now}); err != nil {
		t.Fatal(err)
	}
	if err := control.applyHostRuntimeInventory(HostRuntimeInventory{
		NodeID: identity.NodeID, EntityID: "entity-worker-builder", ObservedAt: now,
		Packages: []HostRuntimePackage{{ID: "xallet.io/script-runner", Version: "0.1.0", Roles: []PackageRole{PackageRoleWorker}, SourceKind: "composition", Capabilities: []string{"worker.apply"}, Status: "active", ObservedAt: now}},
	}); err != nil {
		t.Fatal(err)
	}
	load := Manifest{ID: "98989898-9898-4989-8989-989898989898", ServiceID: "python-worker", Capabilities: []string{"runtime.python"}, Hosts: map[HostKind]HostTarget{
		HostDesktop: {Enabled: true, Driver: &Driver{Kind: DriverProcess, Package: "xallet.io/script-runner", PluginVersion: "0.1.0"}},
	}}
	assessment, err := control.AssessWorkerLoadPlacement(load, load.Hosts[HostDesktop].Driver, LoadPlacementInput{})
	if err != nil {
		t.Fatal(err)
	}
	if assessment.Selected != nil || len(assessment.Candidates) != 1 || assessment.Candidates[0].Reason != "required Builder Package runtime.python is unavailable" {
		t.Fatalf("missing Builder should block Worker placement with a useful reason: %+v", assessment)
	}
}

func TestAssessWorkerLoadPlacementExplainsMissingPackage(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-worker", DisplayName: "Worker Entity"}); err != nil {
		t.Fatal(err)
	}
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	control.now = func() time.Time { return now }
	if _, err := store.UpsertNode(NodeRecordInput{NodeID: identity.NodeID, EntityID: "entity-worker", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: identity.PublicKey, TrustLevel: NodeTrustTrusted, LastSeen: now}); err != nil {
		t.Fatal(err)
	}
	if err := control.applyHostRuntimeInventory(HostRuntimeInventory{NodeID: identity.NodeID, EntityID: "entity-worker", ObservedAt: now}); err != nil {
		t.Fatal(err)
	}
	load := Manifest{ID: "78787878-7878-4787-8787-787878787878", ServiceID: "missing-worker", Hosts: map[HostKind]HostTarget{
		HostDesktop: {Enabled: true, Driver: &Driver{Kind: DriverProcess, Package: "xallet.io/missing-worker"}},
	}}
	assessment, err := control.AssessLoadPlacement(load, load.Hosts[HostDesktop].Driver, LoadPlacementInput{})
	if err != nil {
		t.Fatal(err)
	}
	if assessment.Selected != nil || assessment.BlockedReason == "" || assessment.Resolution.Status != packagekernel.ResolutionUnavailable {
		t.Fatalf("missing Worker Package should be explained as unavailable: %+v", assessment)
	}
}

func TestRuntimeManifestForWorkerPlacementPreservesWorkerDriver(t *testing.T) {
	packageID := "xallet.io/script-runner"
	definition := Manifest{
		ID: "source-load", ServiceID: "scripted-worker",
		Hosts: map[HostKind]HostTarget{HostDesktop: {
			Enabled: true,
			Driver:  &Driver{Kind: DriverProcess, Package: packageID, PluginVersion: "0.1.0", Command: "private-command"},
		}},
	}
	load, err := runtimeManifestForPlacement(definition, LoadPlacement{
		LoadID: "target-load", ServiceID: definition.ServiceID, TargetNodeID: "target-node",
		PackageID: packageID, Revision: 1, Status: LoadPlacementPlanned,
	}, HostDesktop)
	if err != nil {
		t.Fatal(err)
	}
	driver := load.Hosts[HostDesktop].Driver
	if load.ID != "target-load" || driver == nil || driver.Kind != DriverProcess || driver.Package != packageID || driver.PluginVersion != "0.1.0" || driver.Command != "private-command" {
		t.Fatalf("Worker placement must preserve the selected Worker driver: %+v", load)
	}
}

func TestSignedRemoteWorkerPlacementDispatchStartsTargetWorker(t *testing.T) {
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
	nodeA := NodeRecordInput{NodeID: identityA.NodeID, EntityID: "entity-remote-worker", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: identityA.PublicKey, TrustLevel: NodeTrustTrusted}
	nodeB := NodeRecordInput{NodeID: identityB.NodeID, EntityID: "entity-remote-worker", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", PublicKey: identityB.PublicKey, TrustLevel: NodeTrustPaired}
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
		if _, err := control.PutEntity(EntityInput{ID: "entity-remote-worker", DisplayName: "Remote Worker", CoordinatorNodeID: identityA.NodeID}); err != nil {
			t.Fatal(err)
		}
	}
	packageID := "xallet.io/script-runner"
	load := Manifest{
		ID: "89898989-8989-4898-8898-898989898989", ServiceID: "remote-worker", Name: "Remote Worker",
		Capabilities: []string{"worker.task"}, Hosts: map[HostKind]HostTarget{HostDesktop: {
			Enabled: true, Driver: &Driver{Kind: DriverProcess, Package: packageID, PluginVersion: "0.1.0"},
		}},
	}
	if _, err := storeA.RegisterRuntimeManifest(load); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := controlB.applyHostRuntimeInventory(HostRuntimeInventory{
		NodeID: identityB.NodeID, EntityID: "entity-remote-worker", ObservedAt: now,
		Packages: []HostRuntimePackage{{ID: packageID, Version: "0.1.0", Roles: []PackageRole{PackageRoleWorker}, SourceKind: "composition", Capabilities: []string{"worker.apply"}, Status: "active", ObservedAt: now}},
	}); err != nil {
		t.Fatal(err)
	}
	placement := LoadPlacement{
		LoadID: load.ID, ServiceID: load.ServiceID, EntityID: "entity-remote-worker", TargetNodeID: identityB.NodeID,
		PackageID: packageID, Revision: 1, Status: LoadPlacementPlanned, Reason: "selected Worker Package",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := controlA.applyLoadPlacement(placement); err != nil {
		t.Fatal(err)
	}
	grant, err := controlA.UpsertLoadGrant(LoadGrantInput{
		Name: "Remote Worker start", LoadID: load.ID, TargetNodeID: identityB.NodeID,
		Actions: []string{"start"}, Approval: ApprovalAutomatic,
	})
	if err != nil {
		t.Fatal(err)
	}
	approval, authorized, err := controlA.AuthorizeLoadAction(load, placement, "start", grant.ID, "")
	if err != nil || !authorized || approval.Status != LoadApprovalApproved {
		t.Fatalf("authorize remote Worker start: approval=%+v authorized=%t err=%v", approval, authorized, err)
	}
	worker := &handoffWorkerPackage{}
	supervisorB := NewSupervisor(t.TempDir(), HostDesktop, storeB, &fakeRunner{})
	supervisorB.SetPlugin(worker)
	serverB := newLegacyInterfaceTestServer(HostDesktop, NewCatalog([]Manifest{load}), storeB, supervisorB)
	controlA.client = &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		recorder := httptest.NewRecorder()
		serverB.Routes().ServeHTTP(recorder, request)
		return recorder.Result(), nil
	})}
	enabled := true
	if _, err := controlA.UpsertEndpoint(identityB.NodeID, NodeEndpointInput{Capability: "runtime.load.control", URL: "https://worker-target.test/api/loads", Enabled: &enabled}); err != nil {
		t.Fatal(err)
	}
	serverA := newLegacyInterfaceTestServer(HostDesktop, NewCatalog([]Manifest{load}), storeA, NewSupervisor(t.TempDir(), HostDesktop, storeA, &fakeRunner{}))
	record, err := serverA.dispatchRemoteLoadCommand(context.Background(), controlA, load.ID, StatusRunning, approval.ID)
	if err != nil || record.Status != "started" || record.TargetNodeID != identityB.NodeID || record.PackageID != packageID || record.EngineID != "" {
		t.Fatalf("dispatch signed remote Worker: record=%+v err=%v", record, err)
	}
	targetState, found := storeB.Get(load.ID)
	if !found || targetState.Status != StatusRunning || targetState.DesiredStatus != StatusRunning {
		t.Fatalf("target Worker did not start: state=%+v found=%t", targetState, found)
	}
	if len(worker.invocations) != 1 || worker.invocations[0].Operation != pluginprotocol.OperationApply || worker.invocations[0].Authorization == nil || worker.invocations[0].Authorization.Decision != packageprotocol.AuthorizationApproved || worker.invocations[0].Authorization.PackageID != packageID {
		t.Fatalf("target Worker did not receive signed approval context: %+v", worker.invocations)
	}
}

func resolutionTrailHasStep(trail packagekernel.ResolutionTrail, kind packagekernel.ResolutionStepKind, id string) bool {
	for _, step := range trail.Steps {
		if step.Kind == kind && step.ID == id {
			return true
		}
	}
	return false
}
