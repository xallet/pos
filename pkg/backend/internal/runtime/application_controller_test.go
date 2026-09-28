package runtime

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestApplicationControllerResolvesSecretsWithoutPersistingValues(t *testing.T) {
	t.Setenv("XALLET_TEST_SECRET", "from-environment")
	root := t.TempDir()
	secretPath := filepath.Join(root, "token")
	if err := os.WriteFile(secretPath, []byte("from-file\n"), 0o600); err != nil {
		t.Fatalf("write secret: %v", err)
	}
	controller := NewPocketController(NewStore(HostDesktop, NewCatalog(nil)), nil)
	controller.SetRoot(root)
	service := PocketItem{
		Environment: map[string]string{"PLAIN": "value"},
		Secrets: map[string]SecretReference{
			"ENV_SECRET":  {Environment: "XALLET_TEST_SECRET", Required: true},
			"FILE_SECRET": {File: "token", Required: true},
		},
	}
	environment, err := controller.resolveEnvironment(service)
	if err != nil {
		t.Fatalf("resolve environment: %v", err)
	}
	if environment["ENV_SECRET"] != "from-environment" || environment["FILE_SECRET"] != "from-file" {
		t.Fatalf("unexpected resolved secrets: %+v", environment)
	}
	if service.Environment["ENV_SECRET"] != "" || service.Environment["FILE_SECRET"] != "" {
		t.Fatalf("secret values must not be written back into the persisted service spec")
	}
}

type fakeContainerEngine struct {
	id              EngineID
	mu              *sync.Mutex
	ops             *[]string
	fail            map[string]error
	inspect         map[string]EngineInstanceState
	inspectSequence map[string][]EngineInstanceState
	inspectCalls    map[string]int
	inspectWait     chan struct{}
	logText         string
	specs           *[]InstanceSpec
	createStarted   chan struct{}
	createGate      chan struct{}
	createActive    int
	maxCreateActive int
}

type fakeVolumeContainerEngine struct {
	*fakeContainerEngine
}

type fakeContainerListerEngine struct {
	*fakeVolumeContainerEngine
	containers []string
	networks   []string
	volumes    []string
	appTags    map[string][]string
	listErr    error
}

func (e *fakeContainerListerEngine) ListContainers(_ context.Context) ([]string, error) {
	return append([]string(nil), e.containers...), nil
}

func (e *fakeContainerListerEngine) ListPocketContainers(_ context.Context, applicationID string) ([]string, error) {
	if e.listErr != nil {
		return nil, e.listErr
	}
	return append([]string(nil), e.appTags[applicationID]...), nil
}

func (e *fakeContainerListerEngine) ListNetworks(_ context.Context) ([]string, error) {
	return append([]string(nil), e.networks...), nil
}

func (e *fakeContainerListerEngine) ListVolumes(_ context.Context) ([]string, error) {
	return append([]string(nil), e.volumes...), nil
}

func (e *fakeVolumeContainerEngine) EnsureVolume(
	_ context.Context,
	name string,
	_ map[string]string,
) error {
	e.record("ensure-volume " + name)
	return nil
}

func (e *fakeVolumeContainerEngine) RemoveVolume(_ context.Context, name string) error {
	e.record("remove-volume " + name)
	return nil
}

func (e *fakeContainerEngine) ID() EngineID { return e.id }

func (e *fakeContainerEngine) Pull(_ context.Context, image, _ string) error {
	e.record("pull " + image)
	return e.failure("pull")
}

func (e *fakeContainerEngine) Build(_ context.Context, image string, _ ImageBuildSpec, _ string) error {
	e.record("build " + image)
	return e.failure("build")
}

func (e *fakeContainerEngine) Create(ctx context.Context, spec InstanceSpec) (EngineInstance, error) {
	e.record("create " + spec.ServiceID + " " + spec.Name)
	e.mu.Lock()
	e.createActive++
	if e.createActive > e.maxCreateActive {
		e.maxCreateActive = e.createActive
	}
	if e.createStarted != nil {
		select {
		case e.createStarted <- struct{}{}:
		default:
		}
	}
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		e.createActive--
		e.mu.Unlock()
	}()
	if e.createGate != nil {
		select {
		case <-e.createGate:
		case <-ctx.Done():
			return EngineInstance{}, ctx.Err()
		}
	}
	if e.specs != nil {
		e.mu.Lock()
		*e.specs = append(*e.specs, spec)
		e.mu.Unlock()
	}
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

func (e *fakeContainerEngine) Inspect(ctx context.Context, instance EngineInstance) (EngineInstanceState, error) {
	e.record("inspect " + instance.ID)
	if err := e.failure("inspect"); err != nil {
		return EngineInstanceState{}, err
	}
	if e.inspectWait != nil {
		select {
		case <-e.inspectWait:
		case <-ctx.Done():
			return EngineInstanceState{}, ctx.Err()
		}
	}
	if sequence := e.inspectSequence[instance.ID]; len(sequence) > 0 {
		if e.inspectCalls == nil {
			e.inspectCalls = map[string]int{}
		}
		index := e.inspectCalls[instance.ID]
		e.inspectCalls[instance.ID] = index + 1
		if index >= len(sequence) {
			index = len(sequence) - 1
		}
		return sequence[index], nil
	}
	if state, ok := e.inspect[instance.ID]; ok {
		return state, nil
	}
	return EngineInstanceState{Exists: true, Running: true, Status: "running"}, nil
}

func (e *fakeContainerEngine) EnsureNetwork(_ context.Context, name string, _ NetworkSpec) error {
	e.record("ensure-network " + name)
	return e.failure("ensure-network")
}

func (e *fakeContainerEngine) ConnectNetwork(
	_ context.Context,
	instance EngineInstance,
	network string,
	_ []string,
) error {
	e.record("connect-network " + network + " " + instance.ID)
	return e.failure("connect-network")
}

func (e *fakeContainerEngine) RemoveNetwork(_ context.Context, name string) error {
	e.record("remove-network " + name)
	return e.failure("remove-network")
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

func TestApplicationControllerCleansResidualContainers(t *testing.T) {
	t.Parallel()

	operations := &[]string{}
	mu := &sync.Mutex{}
	engine := &fakeContainerListerEngine{
		fakeVolumeContainerEngine: &fakeVolumeContainerEngine{
			fakeContainerEngine: &fakeContainerEngine{
				id: EngineDocker, mu: mu, ops: operations,
			},
		},
		appTags: map[string][]string{
			"app-1": {"c-residual", "c-known"},
		},
	}
	controller := NewPocketController(
		NewStore(HostDesktop, NewCatalog(nil)),
		NewContainerEngineRegistry(engine),
	)

	record := PocketRuntimeRecord{
		ID: "app-1",
		Loads: []Load{{
			ID:             "i-known",
			ServiceID:      "main",
			EngineID:       EngineDocker,
			EngineNativeID: "c-known",
		}},
	}

	// Residual container "c-residual" is not in the record and must be swept;
	// "c-known" is referenced and must be kept.
	if failures := controller.cleanupResidualContainers(context.Background(), record); len(failures) > 0 {
		t.Fatalf("unexpected cleanup failures: %v", failures)
	}

	removed := []string{}
	for _, op := range *operations {
		if strings.Contains(op, " remove ") {
			removed = append(removed, strings.TrimSpace(strings.SplitN(op, " remove ", 2)[1]))
		}
	}
	if len(removed) != 1 || removed[0] != "c-residual" {
		t.Fatalf("expected only residual c-residual removed, got %v", removed)
	}
}

func TestApplicationControllerSkipsUnavailableUnselectedEngine(t *testing.T) {
	t.Parallel()

	docker := &fakeContainerListerEngine{
		fakeVolumeContainerEngine: &fakeVolumeContainerEngine{fakeContainerEngine: &fakeContainerEngine{
			id: EngineDocker, mu: &sync.Mutex{}, ops: &[]string{},
		}},
		appTags: map[string][]string{"app-docker": {"docker-residual"}},
	}
	podman := &fakeContainerListerEngine{
		fakeVolumeContainerEngine: &fakeVolumeContainerEngine{fakeContainerEngine: &fakeContainerEngine{
			id: EnginePodman, mu: &sync.Mutex{}, ops: &[]string{},
		}},
		listErr: errors.New("podman daemon unavailable"),
	}
	controller := NewPocketController(
		NewStore(HostDesktop, NewCatalog(nil)),
		NewContainerEngineRegistry(docker, podman),
	)

	record := PocketRuntimeRecord{
		ID:   "app-docker",
		Plan: PocketPlan{Items: []PlannedItem{{ItemID: "probe", EngineID: EngineDocker}}},
	}
	if failures := controller.cleanupResidualContainers(context.Background(), record); len(failures) > 0 {
		t.Fatalf("unselected unavailable engine must not block cleanup: %v", failures)
	}

	legacyRecord := PocketRuntimeRecord{
		ID: "app-docker-legacy-plan",
		Spec: PocketSpec{Items: map[string]PocketItem{
			"probe": {Extension: PocketItemExtension{Engine: EnginePlacement{Pin: EngineDocker}}},
		}},
	}
	if failures := controller.cleanupResidualContainers(context.Background(), legacyRecord); len(failures) > 0 {
		t.Fatalf("pinned spec must select cleanup engine when plan is absent: %v", failures)
	}
}

func TestApplicationControllerDeduplicatesSharedVolumeLifecycle(t *testing.T) {
	t.Parallel()

	operations := &[]string{}
	engine := &fakeVolumeContainerEngine{fakeContainerEngine: &fakeContainerEngine{
		id: EngineDocker, mu: &sync.Mutex{}, ops: operations,
	}}
	controller := NewPocketController(
		NewStore(HostDesktop, NewCatalog(nil)),
		NewContainerEngineRegistry(engine),
	)
	shared := VolumeSpec{
		Source: "shared-wayland-runtime", Target: "/run/xallet-wayland",
		Type: "named", Lifecycle: "application",
	}
	record := PocketRuntimeRecord{
		ID: "shared-volume",
		Spec: PocketSpec{Items: map[string]PocketItem{
			"surface":         {Volumes: []VolumeSpec{shared}},
			"engine-provider": {Volumes: []VolumeSpec{shared}},
		}},
		Plan: PocketPlan{Items: []PlannedItem{
			{ItemID: "surface", EngineID: EngineDocker},
			{ItemID: "engine-provider", EngineID: EngineDocker},
		}},
	}
	if err := controller.ensureVolumes(context.Background(), record); err != nil {
		t.Fatal(err)
	}
	if failures := controller.cleanupVolumes(context.Background(), record); len(failures) != 0 {
		t.Fatalf("cleanup shared volume: %v", failures)
	}
	want := "docker ensure-volume shared-wayland-runtime\ndocker remove-volume shared-wayland-runtime"
	if got := strings.Join(*operations, "\n"); got != want {
		t.Fatalf("shared volume operations\nwant:\n%s\n\ngot:\n%s", want, got)
	}
}

func TestApplicationControllerAssignsPocketIDFromPlan(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	operations := &[]string{}
	mu := &sync.Mutex{}
	controller := NewPocketController(
		store,
		NewContainerEngineRegistry(
			&fakeContainerEngine{id: EngineDocker, mu: mu, ops: operations},
			&fakeContainerEngine{id: EnginePodman, mu: mu, ops: operations},
		),
	)
	spec := PocketSpec{
		Name: "pocket-id-demo",
		Items: map[string]PocketItem{
			"api": {
				Image: "example/api:1", PullPolicy: "never", Extension: PocketItemExtension{
					Engine: EnginePlacement{Pin: EngineDocker},
					Pocket: "backend-stack",
				},
			},
			"worker": {
				Image: "example/worker:1", PullPolicy: "never", Extension: PocketItemExtension{
					Engine: EnginePlacement{Pin: EngineDocker},
					Pocket: "backend-stack",
				},
			},
			"cron": {
				Image: "example/cron:1", PullPolicy: "never", Extension: PocketItemExtension{
					Engine: EnginePlacement{Pin: EnginePodman},
				},
			},
		},
	}
	plan, err := (PocketPlanner{}).Plan(spec, testEngineInventories())
	if err != nil {
		t.Fatal(err)
	}
	record, err := store.SavePocket(spec, plan)
	if err != nil {
		t.Fatal(err)
	}

	record, err = controller.Up(context.Background(), record.ID)
	if err != nil {
		t.Fatalf("up application: %v", err)
	}
	if len(record.Loads) != 3 {
		t.Fatalf("expected 3 instances, got %+v", record.Loads)
	}

	pocketIDs := map[string]string{}
	for _, instance := range record.Loads {
		pocketIDs[instance.ServiceID] = instance.PocketID
		if instance.PocketID == "" {
			t.Fatalf("instance %s missing pocket id", instance.ServiceID)
		}
	}
	if pocketIDs["api"] == "" || pocketIDs["worker"] == "" || pocketIDs["cron"] == "" {
		t.Fatalf("expected all services to have pockets: %#v", pocketIDs)
	}
	if pocketIDs["api"] != pocketIDs["worker"] {
		t.Fatalf("expected explicit pocket services to share a pocket: %#v", pocketIDs)
	}
	if pocketIDs["api"] == pocketIDs["cron"] {
		t.Fatalf("expected non-overlapping pockets for cron and backend-stack: %#v", pocketIDs)
	}
	pocket, ok := store.GetPocketView(pocketIDs["api"])
	if !ok || len(pocket.Loads) != 2 {
		t.Fatalf("expected shared pocket to own api and worker loads: %#v", pocket)
	}
}

func TestApplicationControllerMountsAndTracksUUIDBackedVolume(t *testing.T) {
	operations := &[]string{}
	created := &[]InstanceSpec{}
	mu := &sync.Mutex{}
	engine := &fakeContainerEngine{id: EngineDocker, mu: mu, ops: operations, specs: created}
	store := NewStore(HostDesktop, NewCatalog(nil))
	controller := NewPocketController(store, NewContainerEngineRegistry(engine))
	root := t.TempDir()
	controller.SetRoot(root)
	spec := PocketSpec{
		Name: "tracked-volume",
		Volumes: map[string]PocketVolumeSpec{
			"data": {Driver: "xallet-local", Scope: "host", Access: "single-writer", Lifecycle: "retain"},
		},
		Items: map[string]PocketItem{
			"api": {
				Image: "example/api:1", PullPolicy: "never",
				Mounts:    []PocketVolumeMount{{Volume: "data", Target: "/data"}},
				Extension: PocketItemExtension{Engine: EnginePlacement{Pin: EngineDocker}},
			},
		},
	}
	plan, err := (PocketPlanner{}).Plan(spec, testEngineInventories())
	if err != nil {
		t.Fatal(err)
	}
	record, err := store.SavePocket(spec, plan)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := controller.Up(context.Background(), record.ID); err != nil {
		t.Fatalf("start application: %v", err)
	}
	if len(*created) != 1 || len((*created)[0].Volumes) != 1 {
		t.Fatalf("unexpected created instance specs %+v", *created)
	}
	volumeID := record.Volumes[0].ID
	wantPath := filepath.Join(root, ".xallet", "storage", "volumes", volumeID)
	mount := (*created)[0].Volumes[0]
	if mount.Source != wantPath || mount.Type != "bind" || mount.Target != "/data" {
		t.Fatalf("unexpected resolved volume mount %+v", mount)
	}
	if err := os.WriteFile(filepath.Join(wantPath, "payload"), []byte("xallet"), 0o600); err != nil {
		t.Fatalf("write volume payload: %v", err)
	}
	view, err := controller.VolumeView(volumeID)
	if err != nil {
		t.Fatal(err)
	}
	if !view.UsageAvailable || view.UsageBytes != 6 || view.Status != PocketVolumeAttached || len(view.Attachments) != 1 {
		t.Fatalf("unexpected tracked volume %+v", view)
	}
	if view.Attachments[0].PocketID != plan.Pockets[0].PocketID {
		t.Fatalf("volume attachment lost PocketID: %+v", view.Attachments[0])
	}
	if _, err := controller.DeleteVolume(context.Background(), volumeID); !errors.Is(err, ErrPocketVolumeInUse) {
		t.Fatalf("expected attached-volume deletion refusal, got %v", err)
	}
	if _, err := controller.Down(context.Background(), record.ID); err != nil {
		t.Fatalf("stop application: %v", err)
	}
	view, err = controller.VolumeView(volumeID)
	if err != nil {
		t.Fatal(err)
	}
	if view.Status != PocketVolumeReady || len(view.Attachments) != 0 || view.UsageBytes != 6 {
		t.Fatalf("retained volume was not released correctly %+v", view)
	}
	view, err = controller.DeleteVolume(context.Background(), volumeID)
	if err != nil {
		t.Fatalf("delete retained volume: %v", err)
	}
	if view.Status != PocketVolumeReleased {
		t.Fatalf("unexpected deleted volume status %+v", view)
	}
	if _, err := os.Stat(wantPath); !os.IsNotExist(err) {
		t.Fatalf("expected retained volume data to be deleted, got %v", err)
	}
}

func TestApplicationControllerDeletesApplicationLifecycleVolume(t *testing.T) {
	operations := &[]string{}
	engine := &fakeContainerEngine{id: EngineDocker, mu: &sync.Mutex{}, ops: operations}
	store := NewStore(HostDesktop, NewCatalog(nil))
	controller := NewPocketController(store, NewContainerEngineRegistry(engine))
	root := t.TempDir()
	controller.SetRoot(root)
	spec := PocketSpec{
		Name: "temporary-volume",
		Volumes: map[string]PocketVolumeSpec{
			"scratch": {Driver: "xallet-local", Lifecycle: "application"},
		},
		Items: map[string]PocketItem{
			"worker": {
				Image: "example/worker:1", PullPolicy: "never",
				Mounts:    []PocketVolumeMount{{Volume: "scratch", Target: "/scratch"}},
				Extension: PocketItemExtension{Engine: EnginePlacement{Pin: EngineDocker}},
			},
		},
	}
	inventories := testEngineInventories()
	for index := range inventories {
		inventories[index].Capabilities = append(inventories[index].Capabilities, "volume.lifecycle")
	}
	plan, err := (PocketPlanner{}).Plan(spec, inventories)
	if err != nil {
		t.Fatal(err)
	}
	record, err := store.SavePocket(spec, plan)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := controller.Up(context.Background(), record.ID); err != nil {
		t.Fatal(err)
	}
	path := controller.pocketVolumePath(record.Volumes[0].ID)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected prepared volume: %v", err)
	}
	if _, err := controller.Down(context.Background(), record.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected application-lifecycle volume removal, got %v", err)
	}
	view, err := controller.VolumeView(record.Volumes[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if view.Status != PocketVolumeReleased || !view.UsageAvailable || view.UsageBytes != 0 {
		t.Fatalf("unexpected released volume view %+v", view)
	}
}

func TestApplicationControllerPreparesAndCleansXalletVolume(t *testing.T) {
	root := t.TempDir()
	controller := NewPocketController(NewStore(HostDesktop, NewCatalog(nil)), nil)
	controller.SetRoot(root)
	volume := VolumeSpec{Source: "shared-data", Target: "/data", Type: "xallet", Lifecycle: "application"}
	record := PocketRuntimeRecord{
		ID: "storage-demo",
		Spec: PocketSpec{Items: map[string]PocketItem{
			"api": {Volumes: []VolumeSpec{volume}},
		}},
		Plan: PocketPlan{Items: []PlannedItem{{ItemID: "api", EngineID: EngineDocker}}},
	}
	if err := controller.ensureVolumes(context.Background(), record); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, ".xallet", "storage", "applications", "storage-demo", "shared-data")
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		t.Fatalf("Xallet volume directory was not prepared: info=%v err=%v", info, err)
	}
	resolved := controller.resolveVolumes(record.ID, []VolumeSpec{volume})
	if len(resolved) != 1 || resolved[0].Type != "bind" || resolved[0].Source != path {
		t.Fatalf("unexpected resolved Xallet volume %+v", resolved)
	}
	if failures := controller.cleanupVolumes(context.Background(), record); len(failures) > 0 {
		t.Fatalf("cleanup Xallet volume: %v", failures)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("application-lifecycle Xallet volume still exists: %v", err)
	}
}

func TestApplicationControllerPublishesServicesThroughXalletGateway(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	spec := PocketSpec{
		Name:     "gateway-controller-demo",
		Networks: map[string]NetworkSpec{"services": {Scope: "xallet"}},
		Items: map[string]PocketItem{
			"api": {
				Image: "example/api:1", PullPolicy: "never", Networks: []string{"services"},
				Extension: PocketItemExtension{
					Engine: EnginePlacement{Pin: EngineDocker},
					Endpoints: map[string]EndpointSpec{
						"http": {Target: 8080, Protocol: "http", Visibility: "application"},
					},
				},
			},
			"worker": {
				Image: "example/worker:1", PullPolicy: "never", Networks: []string{"services"},
				Extension: PocketItemExtension{Engine: EnginePlacement{Pin: EnginePodman}},
			},
		},
	}
	plan, err := (PocketPlanner{}).Plan(spec, testEngineInventories())
	if err != nil {
		t.Fatal(err)
	}
	if plan.Routes[0].GatewayPort != 0 || plan.Routes[0].RequestedPort != 0 {
		t.Fatalf("planning must not allocate runtime ports: %+v", plan.Routes[0])
	}
	if _, err := store.SavePocket(spec, plan); err != nil {
		t.Fatal(err)
	}
	operations := &[]string{}
	created := &[]InstanceSpec{}
	mu := &sync.Mutex{}
	controller := NewPocketController(store, NewContainerEngineRegistry(
		&fakeContainerEngine{id: EngineDocker, mu: mu, ops: operations, specs: created},
		&fakeContainerEngine{id: EnginePodman, mu: mu, ops: operations, specs: created},
	))
	record, err := controller.Up(context.Background(), spec.Name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = controller.Down(context.Background(), spec.Name) })
	if record.Plan.Routes[0].GatewayPort == 0 || len(record.Plan.Routes[0].BackendPorts) != 1 {
		t.Fatalf("gateway ports were not persisted: %+v", record.Plan.Routes[0])
	}
	var api, worker InstanceSpec
	for _, instance := range *created {
		switch instance.ServiceID {
		case "api":
			api = instance
		case "worker":
			worker = instance
		}
	}
	if api.Endpoints["http"].Published != record.Plan.Routes[0].BackendPorts[0] || api.Endpoints["http"].Visibility != "private" {
		t.Fatalf("API was not published behind the gateway: %+v", api.Endpoints)
	}
	if worker.Environment["XALLET_SERVICE_API_HTTP_URL"] != record.Plan.Routes[0].URL ||
		worker.ExtraHosts["api.gateway-controller-demo.xt"] != "host-gateway" {
		t.Fatalf("worker route was not injected: env=%+v hosts=%+v", worker.Environment, worker.ExtraHosts)
	}
}

func TestApplicationGatewayWritesDurableConnectionAudit(t *testing.T) {
	store, err := NewPersistentStore(
		HostDesktop,
		NewCatalog(nil),
		filepath.Join(t.TempDir(), ".xallet", "state.json"),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	if _, err := store.ControlPlane().PutEntity(EntityInput{ID: "entity-audit", DisplayName: "Gateway Audit"}); err != nil {
		t.Fatal(err)
	}
	controller := NewPocketController(store, nil)
	plan, err := controller.gateway.Prepare(context.Background(), PocketPlan{
		PocketID: "audit-demo",
		Items:    []PlannedItem{{ItemID: "api", Replicas: 1}},
		Routes: []PlannedRoute{{
			FromService: "worker", ToService: "api", Endpoint: "tcp",
			Protocol: "tcp", Visibility: "application", Hostname: "api.audit-demo.xt",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = controller.gateway.Stop(context.Background(), "audit-demo") }()
	connection, err := net.DialTimeout(
		"tcp",
		fmt.Sprintf("127.0.0.1:%d", plan.Routes[0].GatewayPort),
		time.Second,
	)
	if err != nil {
		t.Fatal(err)
	}
	_ = connection.Close()
	deadline := time.Now().Add(time.Second)
	for {
		entries, listErr := store.ControlPlane().ListAudit()
		if listErr != nil {
			t.Fatal(listErr)
		}
		accepted, unavailable := false, false
		for _, entry := range entries {
			accepted = accepted || entry.Kind == "APPLICATION_GATEWAY_CONNECTION_ACCEPTED"
			unavailable = unavailable || entry.Kind == "APPLICATION_GATEWAY_UPSTREAM_UNAVAILABLE"
		}
		if accepted && unavailable {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("gateway audit events were not persisted: %+v", entries)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestApplicationControllerStartsDependenciesAndStopsInReverse(t *testing.T) {
	store, controller, operations := testApplicationController(t, nil)

	record, err := controller.Up(context.Background(), "mixed-runtime-demo")
	if err != nil {
		t.Fatalf("up application: %v", err)
	}
	if record.Status != PocketRunning || len(record.Loads) != 3 {
		t.Fatalf("expected running application with three instances, got %+v", record)
	}

	record, err = controller.Up(context.Background(), "mixed-runtime-demo")
	if err != nil {
		t.Fatalf("idempotent up: %v", err)
	}
	if record.Status != PocketRunning {
		t.Fatalf("expected application to remain running, got %s", record.Status)
	}

	record, err = controller.Down(context.Background(), "mixed-runtime-demo")
	if err != nil {
		t.Fatalf("down application: %v", err)
	}
	if record.Status != PocketStopped || len(record.Loads) != 0 {
		t.Fatalf("expected stopped application with no instances, got %+v", record)
	}

	// The parallel observe probe inspects replicas concurrently, so exact
	// inspect ordering is not deterministic. Assert the strict lifecycle
	// ordering of start (dependency before dependent) and stop/remove (reverse),
	// and that every replica was inspected after start and before stop.
	ops := strings.Join(*operations, "\n")
	startOrder := []string{
		"start xallet-mixed-runtime-demo-database-1",
		"start xallet-mixed-runtime-demo-api-1",
		"start xallet-mixed-runtime-demo-worker-1",
	}
	stopOrder := []string{
		"stop xallet-mixed-runtime-demo-worker-1",
		"stop xallet-mixed-runtime-demo-api-1",
		"stop xallet-mixed-runtime-demo-database-1",
	}
	assertOrdered(t, ops, startOrder)
	assertOrdered(t, ops, stopOrder)
	inspectChecks := []struct{ engine, instance string }{
		{"apple-container", "database-1"},
		{"docker", "api-1"},
		{"podman", "worker-1"},
	}
	for _, check := range inspectChecks {
		start := strings.Index(ops, "start xallet-mixed-runtime-demo-"+check.instance)
		stop := strings.Index(ops, "stop xallet-mixed-runtime-demo-"+check.instance)
		inspectOp := strings.Index(ops, check.engine+" inspect xallet-mixed-runtime-demo-"+check.instance)
		if start < 0 || stop < 0 || inspectOp < 0 || inspectOp < start || inspectOp > stop {
			t.Fatalf("inspect %s not within start..stop window:\n%s", check.engine, ops)
		}
	}

	persisted, err := store.GetPocketRuntime("mixed-runtime-demo")
	if err != nil {
		t.Fatalf("get application: %v", err)
	}
	if persisted.Status != PocketStopped {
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
	if record.Status != PocketFailed {
		t.Fatalf("expected failed application, got %s", record.Status)
	}
	if len(record.Loads) != 0 {
		t.Fatalf("expected complete rollback, retained instances %+v", record.Loads)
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

func TestApplicationControllerRollbackRemovesScopedResourcesAndRetainsExplicitVolumes(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	spec := PocketSpec{
		Name:     "rollback-resources",
		Networks: map[string]NetworkSpec{"private": {Internal: true}},
		Items: map[string]PocketItem{"target": {
			Image:    "example/target:1",
			Networks: []string{"private"},
			Volumes: []VolumeSpec{
				{Source: "session-runtime", Target: "/run/session", Type: "named", Lifecycle: "application"},
				{Source: "target-profile", Target: "/data/profile", Type: "named", Lifecycle: "retain"},
			},
			Extension: PocketItemExtension{Engine: EnginePlacement{Pin: EngineDocker}},
		}},
	}
	plan := PocketPlan{PocketID: spec.Name, Name: spec.Name, Items: []PlannedItem{{
		ItemID: "target", EngineID: EngineDocker,
	}}}
	if _, err := store.SavePocket(spec, plan); err != nil {
		t.Fatal(err)
	}
	operations := &[]string{}
	engine := &fakeVolumeContainerEngine{fakeContainerEngine: &fakeContainerEngine{
		id: EngineDocker, mu: &sync.Mutex{}, ops: operations,
		fail: map[string]error{"start": errors.New("target start failed")},
	}}
	controller := NewPocketController(store, NewContainerEngineRegistry(engine))
	if _, err := controller.Up(context.Background(), spec.Name); err == nil {
		t.Fatal("expected startup failure")
	}
	joined := strings.Join(*operations, "\n")
	for _, expected := range []string{
		"docker ensure-volume session-runtime",
		"docker ensure-volume target-profile",
		"docker ensure-network xallet-rollback-resources-private",
		"docker remove xallet-rollback-resources-target-1",
		"docker remove-network xallet-rollback-resources-private",
		"docker remove-volume session-runtime",
	} {
		if !strings.Contains(joined, expected) {
			t.Fatalf("missing rollback operation %q in:\n%s", expected, joined)
		}
	}
	if strings.Contains(joined, "remove-volume target-profile") {
		t.Fatalf("explicitly retained volume was removed:\n%s", joined)
	}
}

func TestApplicationControllerMarksConfiguredUnhealthyServiceFailed(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	spec := PocketSpec{Name: "health-failure", Items: map[string]PocketItem{
		"target": {
			Image: "example/target:1", Health: &ContainerHealthSpec{Command: []string{"check"}},
			Extension: PocketItemExtension{Engine: EnginePlacement{Pin: EngineDocker}},
		},
	}}
	plan := PocketPlan{PocketID: spec.Name, Name: spec.Name, Items: []PlannedItem{{ItemID: "target", EngineID: EngineDocker}}}
	if _, err := store.SavePocket(spec, plan); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	instances := []Load{{
		ID: "health-failure.target.1", ServiceID: "target", Replica: 1,
		EngineID: EngineDocker, EngineNativeID: "xallet-health-failure-target-1",
		Status: LoadRunning, CreatedAt: now, UpdatedAt: now,
	}}
	if _, err := store.SetPocketRuntime(spec.Name, PocketRunning, instances, ""); err != nil {
		t.Fatal(err)
	}
	operations := &[]string{}
	engine := &fakeContainerEngine{
		id: EngineDocker, mu: &sync.Mutex{}, ops: operations,
		inspect: map[string]EngineInstanceState{"xallet-health-failure-target-1": {
			Exists: true, Running: true, Status: "running", Health: "unhealthy", Healthy: false,
		}},
	}
	controller := NewPocketController(store, NewContainerEngineRegistry(engine))
	record, err := controller.Observe(context.Background(), spec.Name)
	if err == nil || record.Status != PocketFailed || !strings.Contains(record.LastError, "target: container health is unhealthy") {
		t.Fatalf("unexpected unhealthy observation: record=%+v err=%v", record, err)
	}
	if record.Loads[0].ObservedAt.IsZero() || record.Loads[0].Health != "unhealthy" {
		t.Fatalf("health observation was not persisted: %+v", record.Loads[0])
	}
}

func TestApplicationControllerWaitsForItemReadinessBeforeRunning(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	spec := PocketSpec{Name: "health-startup", Items: map[string]PocketItem{
		"target": {
			Image:     "example/target:1",
			Health:    &ContainerHealthSpec{Command: []string{"check"}},
			Startup:   &StartupPolicy{DeadlineSeconds: 2},
			Extension: PocketItemExtension{Engine: EnginePlacement{Pin: EngineDocker}},
		},
	}}
	plan := PocketPlan{PocketID: spec.Name, Name: spec.Name, Items: []PlannedItem{{ItemID: "target", EngineID: EngineDocker}}}
	if _, err := store.SavePocket(spec, plan); err != nil {
		t.Fatal(err)
	}
	operations := &[]string{}
	engine := &fakeContainerEngine{
		id: EngineDocker, mu: &sync.Mutex{}, ops: operations,
		inspectSequence: map[string][]EngineInstanceState{
			"xallet-health-startup-target-1": {
				{Exists: true, Running: true, Healthy: false, Health: "starting", Status: "running"},
				{Exists: true, Running: true, Healthy: true, Health: "healthy", Status: "running"},
			},
		},
	}
	controller := NewPocketController(store, NewContainerEngineRegistry(engine))
	record, err := controller.Up(context.Background(), spec.Name)
	if err != nil {
		t.Fatalf("up application: %v", err)
	}
	if record.Status != PocketRunning {
		t.Fatalf("expected running after readiness, got %s", record.Status)
	}
	if engine.inspectCalls["xallet-health-startup-target-1"] < 2 {
		t.Fatalf("expected startup readiness probes before running, got %d", engine.inspectCalls["xallet-health-startup-target-1"])
	}
}

func TestApplicationControllerBoundsSlowReadinessProbeByDeadline(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	operations := &[]string{}
	blocked := make(chan struct{})
	engine := &fakeContainerEngine{
		id: EngineDocker, mu: &sync.Mutex{}, ops: operations, inspectWait: blocked,
	}
	controller := NewPocketController(store, NewContainerEngineRegistry(engine))
	spec := PocketSpec{Items: map[string]PocketItem{"target": {}}}
	loads := []Load{{ServiceID: "target", EngineID: EngineDocker, EngineNativeID: "target-1"}}
	deadline := time.Now().Add(25 * time.Millisecond)
	err := controller.waitForItem(context.Background(), spec, "target", loads, readinessRunning, deadline)
	if err == nil || !strings.Contains(err.Error(), "did not become ready before startup deadline") {
		t.Fatalf("expected bounded startup deadline error, got %v", err)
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

func TestApplicationControllerStartsRequestedReplicas(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	spec := PocketSpec{
		Name: "replica-demo",
		Items: map[string]PocketItem{
			"worker": {
				Image:    "example/worker:1",
				Replicas: 3,
				Extension: PocketItemExtension{
					Engine: EnginePlacement{Pin: EngineDocker},
				},
			},
		},
	}
	plan, err := (PocketPlanner{}).Plan(spec, []EngineInventory{{
		EngineID:     EngineDocker,
		Available:    true,
		Health:       "healthy",
		Capabilities: []string{"image.oci"},
	}})
	if err != nil {
		t.Fatalf("plan replicas: %v", err)
	}
	if _, err := store.SavePocket(spec, plan); err != nil {
		t.Fatalf("save replicas: %v", err)
	}
	operations := &[]string{}
	engine := &fakeContainerEngine{id: EngineDocker, mu: &sync.Mutex{}, ops: operations}
	controller := NewPocketController(store, NewContainerEngineRegistry(engine))

	record, err := controller.Up(context.Background(), spec.Name)
	if err != nil {
		t.Fatalf("start replicas: %v", err)
	}
	if len(record.Loads) != 3 {
		t.Fatalf("expected three replicas, got %+v", record.Loads)
	}
	for replica, instance := range record.Loads {
		if instance.Replica != replica+1 {
			t.Fatalf("unexpected replica identity: %+v", instance)
		}
	}
}

func TestApplicationControllerNeverPullPolicyUsesLocalImage(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	spec := PocketSpec{
		Name: "local-image-demo",
		Items: map[string]PocketItem{
			"provider": {
				Image: "example/provider:local", PullPolicy: "never",
				Extension: PocketItemExtension{
					Engine: EnginePlacement{Pin: EngineDocker},
				},
			},
		},
	}
	plan, err := (PocketPlanner{}).Plan(spec, []EngineInventory{{
		EngineID: EngineDocker, Available: true, Health: "healthy",
		Capabilities: []string{"image.oci"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SavePocket(spec, plan); err != nil {
		t.Fatal(err)
	}
	operations := &[]string{}
	engine := &fakeContainerEngine{id: EngineDocker, mu: &sync.Mutex{}, ops: operations}
	controller := NewPocketController(store, NewContainerEngineRegistry(engine))
	if _, err := controller.Up(context.Background(), spec.Name); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(*operations, "\n")
	if strings.Contains(joined, " pull ") || !strings.Contains(joined, "docker create provider") {
		t.Fatalf("unexpected local-image lifecycle:\n%s", joined)
	}
}

func TestApplicationControllerRollsNetworkedServiceBeforeRemovingPreviousRevision(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	spec := PocketSpec{
		Name:     "rolling-demo",
		Networks: map[string]NetworkSpec{"app": {}},
		Items: map[string]PocketItem{
			"api": {
				Image:    "example/api:1",
				Networks: []string{"app"},
				Extension: PocketItemExtension{
					Engine: EnginePlacement{Pin: EngineDocker},
				},
			},
		},
	}
	inventory := []EngineInventory{{
		EngineID:     EngineDocker,
		Available:    true,
		Health:       "healthy",
		Capabilities: []string{"image.oci", "network.user"},
	}}
	plan, err := (PocketPlanner{}).Plan(spec, inventory)
	if err != nil {
		t.Fatalf("plan initial revision: %v", err)
	}
	if _, err := store.SavePocket(spec, plan); err != nil {
		t.Fatalf("save initial revision: %v", err)
	}
	operations := &[]string{}
	engine := &fakeContainerEngine{id: EngineDocker, mu: &sync.Mutex{}, ops: operations}
	controller := NewPocketController(store, NewContainerEngineRegistry(engine))
	if _, err := controller.Up(context.Background(), spec.Name); err != nil {
		t.Fatalf("start initial revision: %v", err)
	}

	updated := spec
	updated.Items = map[string]PocketItem{"api": spec.Items["api"]}
	api := updated.Items["api"]
	api.Image = "example/api:2"
	updated.Items["api"] = api
	updatedPlan, err := (PocketPlanner{}).Plan(updated, inventory)
	if err != nil {
		t.Fatalf("plan updated revision: %v", err)
	}
	record, err := controller.Update(context.Background(), updated, updatedPlan)
	if err != nil {
		t.Fatalf("rolling update: %v", err)
	}
	if record.Status != PocketRunning || record.Spec.Items["api"].Image != "example/api:2" {
		t.Fatalf("unexpected updated record: %+v", record)
	}
	joined := strings.Join(*operations, "\n")
	startNew := strings.Index(joined, "docker start xallet-rolling-demo-api-r2-1")
	stopOld := strings.Index(joined, "docker stop xallet-rolling-demo-api-1")
	if startNew < 0 || stopOld < 0 || startNew > stopOld {
		t.Fatalf("new revision must start before old revision stops:\n%s", joined)
	}
}

func TestApplicationControllerRolloutDeadlineRollsBackHealthyPreviousRevision(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	spec := PocketSpec{
		Name: "rollout-deadline",
		Extension: PocketExtension{Rollout: PocketRolloutPolicy{
			Strategy:                DefaultPocketRolloutStrategy,
			ProgressDeadlineSeconds: 1,
		}},
		Items: map[string]PocketItem{
			"api": {Image: "example/api:1"},
		},
	}
	inventory := []EngineInventory{{
		EngineID:     EngineDocker,
		Available:    true,
		Health:       "healthy",
		Capabilities: []string{"image.oci", "health.container"},
	}}
	plan, err := (PocketPlanner{}).Plan(spec, inventory)
	if err != nil {
		t.Fatalf("plan initial revision: %v", err)
	}
	if _, err := store.SavePocket(spec, plan); err != nil {
		t.Fatalf("save initial revision: %v", err)
	}
	operations := &[]string{}
	engine := &fakeContainerEngine{id: EngineDocker, mu: &sync.Mutex{}, ops: operations}
	controller := NewPocketController(store, NewContainerEngineRegistry(engine))
	if _, err := controller.Up(context.Background(), spec.Name); err != nil {
		t.Fatalf("start initial revision: %v", err)
	}

	engine.inspectWait = make(chan struct{})
	releaseInspection := time.AfterFunc(1100*time.Millisecond, func() {
		close(engine.inspectWait)
	})
	defer releaseInspection.Stop()
	updated := spec
	updated.Items = map[string]PocketItem{"api": {Image: "example/api:2", Health: &ContainerHealthSpec{Command: []string{"check"}}}}
	updatedPlan, err := (PocketPlanner{}).Plan(updated, inventory)
	if err != nil {
		t.Fatalf("plan updated revision: %v", err)
	}
	record, err := controller.Update(context.Background(), updated, updatedPlan)
	if err == nil || !strings.Contains(err.Error(), "rollout progress deadline exceeded") {
		t.Fatalf("expected rollout deadline error, record=%+v err=%v", record, err)
	}
	if record.Status != PocketRunning || record.Spec.Items["api"].Image != "example/api:1" {
		t.Fatalf("previous healthy revision was not restored: %+v", record)
	}
	joined := strings.Join(*operations, "\n")
	if !strings.Contains(joined, "docker remove xallet-rollout-deadline-api-r2-1") {
		t.Fatalf("timed out replacement was not cleaned up:\n%s", joined)
	}
}

func TestApplicationControllerHonorsUnavailableRolloutLimit(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	spec := PocketSpec{
		Name: "rollout-limits",
		Items: map[string]PocketItem{
			"api": {Image: "example/api:1", Replicas: 2},
		},
	}
	inventory := []EngineInventory{{
		EngineID:     EngineDocker,
		Available:    true,
		Health:       "healthy",
		Capabilities: []string{"image.oci"},
	}}
	plan, err := (PocketPlanner{}).Plan(spec, inventory)
	if err != nil {
		t.Fatalf("plan initial revision: %v", err)
	}
	if _, err := store.SavePocket(spec, plan); err != nil {
		t.Fatalf("save initial revision: %v", err)
	}
	operations := &[]string{}
	engine := &fakeContainerEngine{id: EngineDocker, mu: &sync.Mutex{}, ops: operations}
	controller := NewPocketController(store, NewContainerEngineRegistry(engine))
	if _, err := controller.Up(context.Background(), spec.Name); err != nil {
		t.Fatalf("start initial revision: %v", err)
	}

	maxSurge, maxUnavailable := 0, 1
	updated := spec
	updated.Extension.Rollout = PocketRolloutPolicy{
		Strategy:       DefaultPocketRolloutStrategy,
		MaxSurge:       &maxSurge,
		MaxUnavailable: &maxUnavailable,
	}
	updated.Items = map[string]PocketItem{"api": {Image: "example/api:2", Replicas: 2}}
	updatedPlan, err := (PocketPlanner{}).Plan(updated, inventory)
	if err != nil {
		t.Fatalf("plan updated revision: %v", err)
	}
	if record, err := controller.Update(context.Background(), updated, updatedPlan); err != nil || record.Status != PocketRunning {
		t.Fatalf("rollout with unavailable limit failed: record=%+v err=%v", record, err)
	}
	joined := strings.Join(*operations, "\n")
	firstOldStop := strings.Index(joined, "docker stop xallet-rollout-limits-api-1")
	firstNewCreate := strings.Index(joined, "docker create api xallet-rollout-limits-api-r2-1")
	if firstOldStop < 0 || firstNewCreate < 0 || firstOldStop > firstNewCreate {
		t.Fatalf("maxUnavailable=1,maxSurge=0 must retire an old replica before replacement creation:\n%s", joined)
	}
}

func TestApplicationControllerRollsReplicaBatchesConcurrentlyWithinMaxSurge(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	spec := PocketSpec{
		Name: "rollout-surge",
		Items: map[string]PocketItem{
			"api": {Image: "example/api:1", Replicas: 3},
		},
	}
	inventory := []EngineInventory{{
		EngineID: EngineDocker, Available: true, Health: "healthy",
		Capabilities: []string{"image.oci"},
	}}
	plan, err := (PocketPlanner{}).Plan(spec, inventory)
	if err != nil {
		t.Fatalf("plan initial revision: %v", err)
	}
	if _, err := store.SavePocket(spec, plan); err != nil {
		t.Fatalf("save initial revision: %v", err)
	}
	operations := &[]string{}
	engine := &fakeContainerEngine{id: EngineDocker, mu: &sync.Mutex{}, ops: operations}
	controller := NewPocketController(store, NewContainerEngineRegistry(engine))
	if _, err := controller.Up(context.Background(), spec.Name); err != nil {
		t.Fatalf("start initial revision: %v", err)
	}

	started := make(chan struct{}, 3)
	gate := make(chan struct{})
	engine.createStarted = started
	engine.createGate = gate
	maxSurge, maxUnavailable := 2, 0
	updated := spec
	updated.Extension.Rollout = PocketRolloutPolicy{
		Strategy:       DefaultPocketRolloutStrategy,
		MaxSurge:       &maxSurge,
		MaxUnavailable: &maxUnavailable,
	}
	updated.Items = map[string]PocketItem{"api": {Image: "example/api:2", Replicas: 3}}
	updatedPlan, err := (PocketPlanner{}).Plan(updated, inventory)
	if err != nil {
		t.Fatalf("plan updated revision: %v", err)
	}
	updateDone := make(chan error, 1)
	go func() {
		_, updateErr := controller.Update(context.Background(), updated, updatedPlan)
		updateDone <- updateErr
	}()
	for count := 0; count < 2; count++ {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			close(gate)
			t.Fatalf("maxSurge=2 did not start a two-replica rollout batch")
		}
	}
	engine.mu.Lock()
	maxConcurrent := engine.maxCreateActive
	engine.mu.Unlock()
	if maxConcurrent < 2 {
		close(gate)
		t.Fatalf("expected at least two concurrent provider creates, got %d", maxConcurrent)
	}
	close(gate)
	if err := <-updateDone; err != nil {
		t.Fatalf("concurrent rollout: %v", err)
	}
}

func assertOrdered(t *testing.T, ops string, sequence []string) {
	t.Helper()
	position := -1
	for _, operation := range sequence {
		at := strings.Index(ops, operation)
		if at < 0 {
			t.Fatalf("missing operation %q in:\n%s", operation, ops)
		}
		if at <= position {
			t.Fatalf("expected ordering violation for %q after index %d:\n%s", operation, position, ops)
		}
		position = at
	}
}

func testApplicationController(
	t *testing.T,
	failures map[EngineID]map[string]error,
) (*Store, *PocketController, *[]string) {
	t.Helper()
	store := NewStore(HostDesktop, NewCatalog(nil))
	spec := testFederatedApplicationSpec()
	plan, err := (PocketPlanner{}).Plan(spec, testEngineInventories())
	if err != nil {
		t.Fatalf("plan application: %v", err)
	}
	if _, err := store.SavePocket(spec, plan); err != nil {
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
	controller := NewPocketController(store, NewContainerEngineRegistry(engines...))
	return store, controller, operations
}
