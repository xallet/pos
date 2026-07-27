package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
)

type fakeContainerEngine struct {
	id      EngineID
	mu      *sync.Mutex
	ops     *[]string
	fail    map[string]error
	logText string
}

func (e *fakeContainerEngine) ID() EngineID { return e.id }

func (e *fakeContainerEngine) Pull(_ context.Context, image, _ string) error {
	e.record("pull " + image)
	return e.failure("pull")
}

func (e *fakeContainerEngine) Create(_ context.Context, spec InstanceSpec) (EngineInstance, error) {
	e.record("create " + spec.ServiceID)
	if err := e.failure("create"); err != nil {
		return EngineInstance{}, err
	}
	return EngineInstance{ID: spec.Name, EngineID: e.id}, nil
}

func (e *fakeContainerEngine) Start(_ context.Context, instance EngineInstance) error {
	e.record("start " + instance.ID)
	return e.failure("start")
}

func (e *fakeContainerEngine) Stop(_ context.Context, instance EngineInstance, _ int) error {
	e.record("stop " + instance.ID)
	return e.failure("stop")
}

func (e *fakeContainerEngine) Remove(_ context.Context, instance EngineInstance) error {
	e.record("remove " + instance.ID)
	return e.failure("remove")
}

func (e *fakeContainerEngine) Logs(_ context.Context, instance EngineInstance, tail int) (string, error) {
	e.record(fmt.Sprintf("logs %s %d", instance.ID, tail))
	return e.logText, e.failure("logs")
}

func (e *fakeContainerEngine) record(operation string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	*e.ops = append(*e.ops, string(e.id)+" "+operation)
}

func (e *fakeContainerEngine) failure(operation string) error {
	if e.fail == nil {
		return nil
	}
	return e.fail[operation]
}

func TestApplicationControllerStartsDependenciesAndStopsInReverse(t *testing.T) {
	store, controller, operations := testApplicationController(t, nil)

	record, err := controller.Up(context.Background(), "mixed-runtime-demo")
	if err != nil {
		t.Fatalf("up application: %v", err)
	}
	if record.Status != ApplicationRunning || len(record.Instances) != 3 {
		t.Fatalf("expected running application with three instances, got %+v", record)
	}

	record, err = controller.Up(context.Background(), "mixed-runtime-demo")
	if err != nil {
		t.Fatalf("idempotent up: %v", err)
	}
	if record.Status != ApplicationRunning {
		t.Fatalf("expected application to remain running, got %s", record.Status)
	}

	record, err = controller.Down(context.Background(), "mixed-runtime-demo")
	if err != nil {
		t.Fatalf("down application: %v", err)
	}
	if record.Status != ApplicationStopped || len(record.Instances) != 0 {
		t.Fatalf("expected stopped application with no instances, got %+v", record)
	}

	want := []string{
		"apple-container pull postgres:18",
		"apple-container create database",
		"apple-container start xallet-mixed-runtime-demo-database-1",
		"docker pull ghcr.io/example/api:1.4.0",
		"docker create api",
		"docker start xallet-mixed-runtime-demo-api-1",
		"podman pull ghcr.io/example/worker:1.4.0",
		"podman create worker",
		"podman start xallet-mixed-runtime-demo-worker-1",
		"podman stop xallet-mixed-runtime-demo-worker-1",
		"podman remove xallet-mixed-runtime-demo-worker-1",
		"docker stop xallet-mixed-runtime-demo-api-1",
		"docker remove xallet-mixed-runtime-demo-api-1",
		"apple-container stop xallet-mixed-runtime-demo-database-1",
		"apple-container remove xallet-mixed-runtime-demo-database-1",
	}
	if strings.Join(*operations, "\n") != strings.Join(want, "\n") {
		t.Fatalf("unexpected lifecycle order\nwant:\n%s\n\ngot:\n%s", strings.Join(want, "\n"), strings.Join(*operations, "\n"))
	}

	persisted, err := store.GetApplication("mixed-runtime-demo")
	if err != nil {
		t.Fatalf("get application: %v", err)
	}
	if persisted.Status != ApplicationStopped {
		t.Fatalf("expected persisted stopped status, got %s", persisted.Status)
	}
}

func TestApplicationControllerRollsBackPartialStartup(t *testing.T) {
	_, controller, operations := testApplicationController(t, map[EngineID]map[string]error{
		EnginePodman: {"start": errors.New("podman start failed")},
	})

	record, err := controller.Up(context.Background(), "mixed-runtime-demo")
	if err == nil || !strings.Contains(err.Error(), "podman start failed") {
		t.Fatalf("expected podman start failure, got %v", err)
	}
	if record.Status != ApplicationFailed {
		t.Fatalf("expected failed application, got %s", record.Status)
	}
	if len(record.Instances) != 0 {
		t.Fatalf("expected complete rollback, retained instances %+v", record.Instances)
	}

	got := strings.Join(*operations, "\n")
	for _, expected := range []string{
		"podman remove xallet-mixed-runtime-demo-worker-1",
		"docker stop xallet-mixed-runtime-demo-api-1",
		"docker remove xallet-mixed-runtime-demo-api-1",
		"apple-container stop xallet-mixed-runtime-demo-database-1",
		"apple-container remove xallet-mixed-runtime-demo-database-1",
	} {
		if !strings.Contains(got, expected) {
			t.Fatalf("expected rollback operation %q in\n%s", expected, got)
		}
	}
}

func TestApplicationControllerReturnsServiceLogs(t *testing.T) {
	_, controller, operations := testApplicationController(t, nil)
	if _, err := controller.Up(context.Background(), "mixed-runtime-demo"); err != nil {
		t.Fatalf("up application: %v", err)
	}
	logs, err := controller.Logs(context.Background(), "mixed-runtime-demo", "api", 75)
	if err != nil {
		t.Fatalf("read logs: %v", err)
	}
	if logs != "docker logs" {
		t.Fatalf("expected docker logs, got %q", logs)
	}
	if !strings.Contains(strings.Join(*operations, "\n"), "docker logs xallet-mixed-runtime-demo-api-1 75") {
		t.Fatalf("expected logs operation in %v", *operations)
	}
}

func testApplicationController(
	t *testing.T,
	failures map[EngineID]map[string]error,
) (*Store, *ApplicationController, *[]string) {
	t.Helper()
	store := NewStore(HostDesktop, NewCatalog(nil))
	spec := testFederatedApplicationSpec()
	plan, err := (ApplicationPlanner{}).Plan(spec, testEngineInventories())
	if err != nil {
		t.Fatalf("plan application: %v", err)
	}
	if _, err := store.SaveApplication(spec, plan); err != nil {
		t.Fatalf("save application: %v", err)
	}

	operations := &[]string{}
	mu := &sync.Mutex{}
	engines := []ContainerEngine{}
	for _, id := range []EngineID{EngineDocker, EnginePodman, EngineAppleContainer} {
		engines = append(engines, &fakeContainerEngine{
			id:      id,
			mu:      mu,
			ops:     operations,
			fail:    failures[id],
			logText: string(id) + " logs",
		})
	}
	controller := NewApplicationController(store, NewContainerEngineRegistry(engines...))
	return store, controller, operations
}
