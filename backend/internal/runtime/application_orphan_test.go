package runtime

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/akive/xallet/backend/internal/display"
)

func TestApplicationControllerReconcileOrphansRemovesUnreferencedResources(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	operations := &[]string{}
	engine := &fakeContainerListerEngine{
		fakeVolumeContainerEngine: &fakeVolumeContainerEngine{
			fakeContainerEngine: &fakeContainerEngine{id: EngineDocker, mu: &sync.Mutex{}, ops: operations},
		},
		containers: []string{
			"xallet-app-api-1",
			"xallet-stale-target-1",
			"unmanaged-random-container",
		},
		networks: []string{
			"xallet-app-display",
			"xallet-stale-display",
		},
		volumes: []string{
			"xallet-app-data",
			"xallet-stale-data",
		},
	}
	controller := NewApplicationController(store, NewContainerEngineRegistry(engine))

	record := ApplicationRecord{
		ID: "app",
		Instances: []ApplicationInstance{{
			EngineID: EngineDocker, EngineNativeID: "xallet-app-api-1",
		}},
		Spec: ApplicationSpec{
			Name:     "app",
			Networks: map[string]NetworkSpec{"display": {}},
			Services: map[string]ApplicationService{
				"api": {Volumes: []VolumeSpec{{Source: "xallet-app-data"}}},
			},
		},
	}
	if _, err := store.SaveApplication(record.Spec, displaySessionTestPlan(record.Spec)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetApplicationRuntime(record.ID, ApplicationRunning, record.Instances, ""); err != nil {
		t.Fatal(err)
	}

	failures := controller.ReconcileOrphans(context.Background())
	if len(failures) != 0 {
		t.Fatalf("orphan reconcile failures: %v", failures)
	}
	joined := strings.Join(*operations, "\n")
	for _, wanted := range []string{
		"docker remove xallet-stale-target-1",
		"docker remove-network xallet-stale-display",
		"docker remove-volume xallet-stale-data",
	} {
		if !strings.Contains(joined, wanted) {
			t.Errorf("expected %q in orphan cleanup:\n%s", wanted, joined)
		}
	}
	for _, unwanted := range []string{
		"docker remove xallet-app-api-1",
		"docker remove-network xallet-app-display",
		"docker remove-volume xallet-app-data",
	} {
		if strings.Contains(joined, unwanted) {
			t.Errorf("referenced resource was removed unexpectedly: %s\n%s", unwanted, joined)
		}
	}
}

func TestApplicationControllerReconcileOrphansKeepsStoppedInstances(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	operations := &[]string{}
	engine := &fakeContainerListerEngine{
		fakeVolumeContainerEngine: &fakeVolumeContainerEngine{
			fakeContainerEngine: &fakeContainerEngine{id: EngineDocker, mu: &sync.Mutex{}, ops: operations},
		},
		containers: []string{"xallet-app-api-1"},
		networks:   []string{"xallet-app-display"},
		volumes:    []string{},
	}
	controller := NewApplicationController(store, NewContainerEngineRegistry(engine))

	record := ApplicationRecord{
		ID: "app",
		Instances: []ApplicationInstance{{
			EngineID: EngineDocker, EngineNativeID: "xallet-app-api-1",
		}},
		Spec: ApplicationSpec{
			Name:     "app",
			Networks: map[string]NetworkSpec{"display": {}},
			Services: map[string]ApplicationService{"api": {}},
		},
	}
	if _, err := store.SaveApplication(record.Spec, displaySessionTestPlan(record.Spec)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetApplicationRuntime(record.ID, ApplicationStopped, record.Instances, ""); err != nil {
		t.Fatal(err)
	}

	if failures := controller.ReconcileOrphans(context.Background()); len(failures) != 0 {
		t.Fatalf("orphan reconcile failures: %v", failures)
	}
	if joined := strings.Join(*operations, "\n"); strings.Contains(joined, "remove ") {
		t.Fatalf("stopped-but-persisted resources were treated as orphans:\n%s", joined)
	}
}

func TestApplicationControllerReconcileOrphansSkipsAppleContainer(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	operations := &[]string{}
	apple := &fakeContainerEngine{id: EngineAppleContainer, mu: &sync.Mutex{}, ops: operations}
	controller := NewApplicationController(store, NewContainerEngineRegistry(apple))

	if failures := controller.ReconcileOrphans(context.Background()); len(failures) != 0 {
		t.Fatalf("orphan reconcile on non-lister engine: %v", failures)
	}
	if len(*operations) != 0 {
		t.Fatalf("non-lister engine was touched: %v", *operations)
	}
}

func TestOCIDisplaySessionOrphanSweepRemovesForcedExitLeftovers(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	spec := testOCIDisplaySessionSpec(display.SurfaceOCIX11)
	application, err := BuildOCIDisplaySessionApplication(
		spec,
		testOCIProviderManifest(), testOCITargetManifest(),
	)
	if err != nil {
		t.Fatal(err)
	}
	plan := displaySessionTestPlan(application)
	if _, err := store.SaveApplication(application, plan); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetApplicationDesired(application.Name, ApplicationStopped); err != nil {
		t.Fatal(err)
	}

	operations := &[]string{}
	engine := &fakeContainerListerEngine{
		fakeVolumeContainerEngine: &fakeVolumeContainerEngine{
			fakeContainerEngine: &fakeContainerEngine{id: EngineDocker, mu: &sync.Mutex{}, ops: operations},
		},
		containers: []string{"xallet-display-session-browser-one-target-1"},
		networks:   []string{"xallet-stale-display-network"},
	}
	controller := NewApplicationController(store, NewContainerEngineRegistry(engine))

	if failures := controller.ReconcileOrphans(context.Background()); len(failures) != 0 {
		t.Fatalf("orphan reconcile failures: %v", failures)
	}
	joined := strings.Join(*operations, "\n")
	for _, wanted := range []string{
		"docker remove xallet-display-session-browser-one-target-1",
		"docker remove-network xallet-stale-display-network",
	} {
		if !strings.Contains(joined, wanted) {
			t.Errorf("expected %q in display session orphan cleanup:\n%s", wanted, joined)
		}
	}
}

func TestSupervisorOrphanSweepIsThrottled(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	operations := &[]string{}
	engine := &fakeContainerListerEngine{
		fakeVolumeContainerEngine: &fakeVolumeContainerEngine{
			fakeContainerEngine: &fakeContainerEngine{id: EngineDocker, mu: &sync.Mutex{}, ops: operations},
		},
		containers: []string{"xallet-orphan-one"},
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	supervisor.SetOCIRuntime(
		NewEngineRegistry(),
		NewContainerEngineRegistry(engine),
	)
	supervisor.now = func() time.Time { return time.Unix(0, 0).UTC() }
	supervisor.reconcileOrphans(context.Background())
	supervisor.reconcileOrphans(context.Background())
	joined := strings.Join(*operations, "\n")
	if count := strings.Count(joined, "remove xallet-orphan-one"); count != 1 {
		t.Fatalf("orphan sweep ran %d times in one window, want 1:\n%s", count, joined)
	}
}
