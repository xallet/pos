package runtime

import (
	"context"
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestRunnerImplementationRequiresSelectedPackage(t *testing.T) {
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, NewStore(HostDesktop, NewCatalog(nil)), nil)
	supervisor.SetCompositionConfigured(true)
	err := supervisor.validateRunnerImplementation(&Driver{
		Kind: DriverProcess, ImplementationPackage: "xallet.io/process-runner",
	})
	if err == nil || err.Error() != "runner implementation Package \"xallet.io/process-runner\" is not selected" {
		t.Fatalf("expected missing implementation Package error, got %v", err)
	}
}

func TestRunnerImplementationEnforcesPackageRole(t *testing.T) {
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, NewStore(HostDesktop, NewCatalog(nil)), nil)
	organizer := &recordingVirtualizerActionPackage{}
	organizerID := organizer.ID()
	supervisor.SetPlugin(organizer)
	err := supervisor.validateRunnerImplementation(&Driver{
		Kind: DriverProcess, ImplementationPackage: organizerID,
	})
	if err == nil || err.Error() != "runner implementation Package \"xallet.io/virtualizer-organizer\" does not declare the worker role" {
		t.Fatalf("expected role mismatch error, got %v", err)
	}
}

func TestRunnerImplementationAcceptsSelectedProcessWorker(t *testing.T) {
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, NewStore(HostDesktop, NewCatalog(nil)), nil)
	worker := &recordingWorkerPackage{}
	supervisor.SetPlugin(worker)
	driver := &Driver{Kind: DriverProcess, ImplementationPackage: worker.ID(), PluginVersion: "^0.1.0"}
	if err := supervisor.validateRunnerImplementation(driver); err != nil {
		t.Fatalf("selected process Worker Package was rejected: %v", err)
	}
	if !containsPluginKind(worker.Descriptor().Kinds, pluginprotocol.KindWorker) {
		t.Fatal("test Worker does not expose the Worker kind")
	}
}

func TestDeclarativeProcessRunnerDispatchesThroughSelectedWorker(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	pocket, err := store.UpsertPocket(PocketInput{
		ID: "abababab-abab-4aba-8aba-abababababab",
		Items: []PocketItemInput{{
			ID: "declarative-process-item", Kind: PocketItemWorker, Source: "declarative-process",
			Plugin:        &PluginReference{Source: "xallet.io/script-runner"},
			Configuration: map[string]any{"command": "this-command-must-not-run"},
			Approval:      "approval-declarative-process", DesiredStatus: string(StatusRunning),
		}},
	})
	if err != nil {
		t.Fatalf("materialize declarative process Pocket: %v", err)
	}
	load, found := store.GetRuntimeManifest(pocket.Items[0].LoadIDs[0])
	if !found {
		t.Fatal("declarative process Load was not materialized")
	}
	load.Hosts[HostDesktop] = HostTarget{
		Enabled: true,
		Driver:  &Driver{Kind: DriverProcess, ImplementationPackage: "xallet.io/script-runner", TargetPackage: "package:worker/declarative-process", Command: "this-command-must-not-run"},
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	worker := &recordingWorkerPackage{}
	supervisor.SetPlugin(worker)

	state, err := supervisor.Start(context.Background(), load)
	if err != nil {
		t.Fatalf("declarative process runner failed: state=%+v err=%v", state, err)
	}
	if len(worker.invocations) != 1 {
		t.Fatalf("expected one selected Worker invocation, got %d", len(worker.invocations))
	}
	invocation := worker.invocations[0]
	if invocation.PackageID != worker.ID() || invocation.TargetPackageID != "package:worker/declarative-process" || invocation.Driver == nil || invocation.Driver.Command != "this-command-must-not-run" {
		t.Fatalf("declarative process did not dispatch the selected Worker Package: %+v", invocation)
	}
	if state.Status != StatusStopped || state.DesiredStatus != StatusStopped {
		t.Fatalf("one-shot selected Worker should complete normally, got %+v", state)
	}
}

func TestDeclarativeProcessRunnerDoesNotFallBackWhenImplementationIsMissing(t *testing.T) {
	load := Manifest{
		ID: "missing-process-implementation", ServiceID: "missing-process-implementation",
		Hosts: map[HostKind]HostTarget{HostDesktop: {
			Enabled: true,
			Driver:  &Driver{Kind: DriverProcess, ImplementationPackage: "xallet.io/missing-process-runner", Command: "echo"},
		}},
	}
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	supervisor.SetCompositionConfigured(true)

	state, err := supervisor.Start(context.Background(), load)
	if err == nil || state.Status != StatusUnsupported {
		t.Fatalf("missing process implementation should be unsupported, state=%+v err=%v", state, err)
	}
}

func TestProvisioningRunnersCannotBeStartedAsStandaloneLoads(t *testing.T) {
	for _, kind := range []DriverKind{DriverScriptedLoad, DriverPackageInstall} {
		t.Run(string(kind), func(t *testing.T) {
			load := Manifest{
				ID: "provisioning-only-" + string(kind), ServiceID: "provisioning-only-" + string(kind),
				Hosts: map[HostKind]HostTarget{HostDesktop: {
					Enabled: true,
					Driver:  &Driver{Kind: kind, ImplementationPackage: "xallet.io/example-provisioner", Package: "example"},
				}},
			}
			store := NewStore(HostDesktop, NewCatalog(nil))
			supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)

			state, err := supervisor.Start(context.Background(), load)
			if err == nil || state.Status != StatusUnsupported || state.Message != provisioningRunnerMessage(kind) {
				t.Fatalf("expected explicit provisioning-only failure, state=%+v err=%v", state, err)
			}
			if state.DesiredStatus == StatusRunning {
				t.Fatal("standalone provisioning start must not leave a running desired state")
			}

			stopped, stopErr := supervisor.Stop(context.Background(), load)
			if stopErr != nil || stopped.Status != StatusStopped || stopped.Message != "provisioning runner has no standalone lifecycle" {
				t.Fatalf("expected harmless provisioning stop, state=%+v err=%v", stopped, stopErr)
			}
		})
	}
}
