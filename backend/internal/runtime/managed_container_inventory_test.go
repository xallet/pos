package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type listedManagedContainerEngine struct {
	ContainerEngine
	containerIDs         []string
	observedContainerIDs []string
	networkIDs           []string
	observedNetworkIDs   []string
	volumeIDs            []string
	observedVolumeIDs    []string
	stats                map[string]string
}

type failedManagedListingEngine struct {
	ContainerEngine
	observedContainerIDs []string
}

func (failedManagedListingEngine) ListContainers(context.Context) ([]string, error) {
	return nil, errors.New("managed label query unavailable")
}

func (failedManagedListingEngine) ListNetworks(context.Context) ([]string, error) { return nil, nil }
func (failedManagedListingEngine) ListVolumes(context.Context) ([]string, error)  { return nil, nil }

func (e failedManagedListingEngine) ListObservedContainers(context.Context) ([]string, error) {
	return append([]string(nil), e.observedContainerIDs...), nil
}

func (e listedManagedContainerEngine) ListContainers(context.Context) ([]string, error) {
	return append([]string(nil), e.containerIDs...), nil
}

func (e listedManagedContainerEngine) ListObservedContainers(context.Context) ([]string, error) {
	if e.observedContainerIDs == nil {
		return append([]string(nil), e.containerIDs...), nil
	}
	return append([]string(nil), e.observedContainerIDs...), nil
}

func (e listedManagedContainerEngine) ListNetworks(context.Context) ([]string, error) {
	return append([]string(nil), e.networkIDs...), nil
}
func (e listedManagedContainerEngine) ListVolumes(context.Context) ([]string, error) {
	return append([]string(nil), e.volumeIDs...), nil
}
func (e listedManagedContainerEngine) ListObservedNetworks(context.Context) ([]string, error) {
	if e.observedNetworkIDs == nil {
		return append([]string(nil), e.networkIDs...), nil
	}
	return append([]string(nil), e.observedNetworkIDs...), nil
}
func (e listedManagedContainerEngine) ListObservedVolumes(context.Context) ([]string, error) {
	if e.observedVolumeIDs == nil {
		return append([]string(nil), e.volumeIDs...), nil
	}
	return append([]string(nil), e.observedVolumeIDs...), nil
}

func (e listedManagedContainerEngine) Stats(context.Context, EngineInstance) (map[string]string, error) {
	return cloneStringMap(e.stats), nil
}

type computerMonitorProbe struct{ inventory EngineInventory }

func (p computerMonitorProbe) ID() EngineID { return p.inventory.EngineID }

func (p computerMonitorProbe) Probe(context.Context) EngineInventory {
	value := cloneEngineInventory(p.inventory)
	value.ObservedAt = time.Now().UTC()
	return value
}

type blockingInspectContainerEngine struct {
	ContainerEngine
	observedContainerIDs []string
}

func (e blockingInspectContainerEngine) ListObservedContainers(context.Context) ([]string, error) {
	return append([]string(nil), e.observedContainerIDs...), nil
}

func (blockingInspectContainerEngine) Inspect(ctx context.Context, _ EngineInstance) (EngineInstanceState, error) {
	<-ctx.Done()
	return EngineInstanceState{}, ctx.Err()
}

func TestObserveLocalOCIResourcesUsesSafeRuntimeObjects(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatalf("put entity: %v", err)
	}
	if _, err := control.PublishLocalRuntimeInventory([]EngineInventory{{
		EngineID: EnginePodman, Available: true, Health: "healthy", ObservedAt: time.Now().UTC(),
	}}); err != nil {
		t.Fatalf("publish inventory: %v", err)
	}
	ops := []string{}
	engine := &fakeContainerEngine{
		id: EnginePodman, mu: &sync.Mutex{}, ops: &ops,
		inspect: map[string]EngineInstanceState{"native-private-container-id": {Exists: true, Running: true, Status: "running", Healthy: true, Health: "healthy"}},
	}
	registry := NewContainerEngineRegistry(listedManagedContainerEngine{
		ContainerEngine: engine, containerIDs: []string{"native-private-container-id"},
		stats: map[string]string{"CPUPerc": "12.5%", "MemUsage": "10.5MiB / 1GiB"},
	})
	observed, err := control.ObserveLocalOCIResources(context.Background(), registry)
	if err != nil {
		t.Fatalf("observe managed containers: %v", err)
	}
	objects := managedContainerObjects(observed.Computer.Objects)
	if len(objects) != 1 {
		t.Fatalf("expected one managed container observation, got %+v", objects)
	}
	object := objects[0]
	if object.RuntimeID != EnginePodman || object.PackageID != ociPackageID(EnginePodman) || object.Status != "running" || object.Health != "healthy" || object.Ownership != "managed" || object.CPUPercent != 12.5 || object.MemoryBytes != uint64(10.5*1024*1024) || !object.CPUObserved || !object.MemoryObserved {
		t.Fatalf("unexpected managed container observation: %+v", object)
	}
	if strings.Contains(object.ID, "native-private-container-id") || object.Name != "" {
		t.Fatalf("native container identity must not escape into Computer inventory: %+v", object)
	}
	if object.ID != managedContainerObservationID(EnginePodman, "native-private-container-id") {
		t.Fatalf("managed container observation id must be stable: %+v", object)
	}

	again, err := control.ObserveLocalOCIResources(context.Background(), registry)
	if err != nil || len(managedContainerObjects(again.Computer.Objects)) != 1 {
		t.Fatalf("re-observe should replace, not duplicate, managed containers: %+v err=%v", again.Computer.Objects, err)
	}
}

func TestManagedContainerObservationDoesNotRefreshComputerInventory(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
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
	operations := []string{}
	registry := NewContainerEngineRegistry(listedManagedContainerEngine{
		ContainerEngine: &fakeContainerEngine{id: EnginePodman, mu: &sync.Mutex{}, ops: &operations, inspect: map[string]EngineInstanceState{
			"native-id": {Exists: true, Running: true, Status: "running", Health: "healthy"},
		}},
		containerIDs: []string{"native-id"},
	})
	observed, err := control.ObserveLocalOCIResources(context.Background(), registry)
	if err != nil {
		t.Fatal(err)
	}
	if observed.Computer.Health.Status != "stale" || observed.Computer.Health.InventoryFresh || len(managedContainerObjects(observed.Objects)) != 1 {
		t.Fatalf("container telemetry must not refresh stale Computer inventory: %+v", observed.Computer)
	}
}

func TestObserveLocalContainersKeepsExternalOwnershipAndPrivacyBoundary(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatal(err)
	}
	if _, err := control.PublishLocalRuntimeInventory([]EngineInventory{{EngineID: EnginePodman, Available: true, Health: "healthy", Capabilities: []string{"container.metrics"}}}); err != nil {
		t.Fatal(err)
	}
	operations := []string{}
	engine := &fakeContainerEngine{id: EnginePodman, mu: &sync.Mutex{}, ops: &operations, inspect: map[string]EngineInstanceState{
		"xallet-native-id":   {Exists: true, Running: true, Status: "running", Healthy: true, Health: "healthy"},
		"external-native-id": {Exists: true, Running: true, Status: "running", Healthy: false, Health: "unhealthy"},
	}}
	observed, err := control.ObserveLocalOCIResources(context.Background(), NewContainerEngineRegistry(listedManagedContainerEngine{
		ContainerEngine: engine, containerIDs: []string{"xallet-native-id"}, observedContainerIDs: []string{"xallet-native-id", "external-native-id"},
		stats: map[string]string{"CPUPerc": "7%", "MemUsage": "8MiB / 1GiB"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	var managed, external HostRuntimeObject
	for _, object := range observed.Computer.Objects {
		switch object.Ownership {
		case "managed":
			managed = object
		case "observed":
			if object.Kind == HostRuntimeKindContainer && object.Source == "oci-runtime" {
				external = object
			}
		}
	}
	if managed.ID == "" || external.ID == "" || managed.Source != "xallet-runtime" || external.Source != "oci-runtime" || external.Health != "unhealthy" {
		t.Fatalf("managed and external Containers must remain distinct: managed=%+v external=%+v", managed, external)
	}
	if strings.Contains(external.ID, "external-native-id") || external.Name != "" || external.Ownership != "observed" {
		t.Fatalf("external Container observation leaked private engine identity: %+v", external)
	}
	health := observed.Computer.Health
	if health.Status != "healthy" || !health.ResourcePressureKnown || health.ObservedContainerCount != 2 || health.ManagedContainerCount != 1 || health.ExternalContainerCount != 1 || health.ExternalUnhealthyContainerCount != 1 || health.UnhealthyContainerCount != 0 || health.ExternalCPUPercent != 7 || health.ExternalMemoryBytes != 8*1024*1024 {
		t.Fatalf("external Containers must be observable without degrading Xallet-managed runtime health: %+v", health)
	}
}

func TestObserveLocalOCIResourcesKeepsExternalNetworksAndVolumesReadOnly(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatal(err)
	}
	if _, err := control.PublishLocalRuntimeInventory([]EngineInventory{{EngineID: EngineDocker, Available: true, Health: "healthy"}}); err != nil {
		t.Fatal(err)
	}
	engine := &fakeContainerEngine{id: EngineDocker, mu: &sync.Mutex{}, ops: &[]string{}, inspect: map[string]EngineInstanceState{}}
	observed, err := control.ObserveLocalOCIResources(context.Background(), NewContainerEngineRegistry(listedManagedContainerEngine{
		ContainerEngine: engine,
		networkIDs:      []string{"xallet-network"}, observedNetworkIDs: []string{"xallet-network", "external-network"},
		volumeIDs: []string{"xallet-volume"}, observedVolumeIDs: []string{"xallet-volume", "external-volume"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []struct{ kind, source, ownership string }{
		{HostRuntimeKindNetwork, "xallet-runtime", "managed"}, {HostRuntimeKindNetwork, "oci-runtime", "observed"},
		{HostRuntimeKindVolume, "xallet-runtime", "managed"}, {HostRuntimeKindVolume, "oci-runtime", "observed"},
	} {
		found := false
		for _, object := range observed.Computer.Objects {
			if object.Kind == want.kind && object.Source == want.source && object.Ownership == want.ownership {
				found = true
				if strings.Contains(object.ID, "xallet-") || strings.Contains(object.ID, "external-") || object.Name != "" {
					t.Fatalf("OCI resource observation leaked engine-native identity: %+v", object)
				}
			}
		}
		if !found {
			t.Fatalf("missing %s %s resource observation: %+v", want.ownership, want.kind, observed.Computer.Objects)
		}
	}
	health := observed.Computer.Health
	if health.ManagedNetworkCount != 1 || health.ExternalNetworkCount != 1 || health.ManagedVolumeCount != 1 || health.ExternalVolumeCount != 1 {
		t.Fatalf("Computer health must summarize observed OCI infrastructure ownership: %+v", health)
	}
	for _, engineObservation := range observed.Computer.OCIResourceObservation.Engines {
		if engineObservation.EngineID == EngineDocker && (engineObservation.NetworkStatus != "complete" || engineObservation.VolumeStatus != "complete") {
			t.Fatalf("successful OCI resource scans must be recorded independently: %+v", engineObservation)
		}
	}
}

func TestContainerObservationRequiresExplicitOwnership(t *testing.T) {
	for _, object := range []HostRuntimeObject{
		{Kind: HostRuntimeKindContainer, Source: "xallet-runtime"},
		{Kind: HostRuntimeKindContainer, Source: "oci-runtime", Ownership: "managed"},
		{Kind: HostRuntimeKindContainer, Source: "xallet-runtime", Ownership: "observed"},
		{Kind: HostRuntimeKindLayer, Source: "host", Ownership: "observed"},
		{Kind: HostRuntimeKindContainer, Source: "oci-runtime", Ownership: "observed", Name: "private-process"},
		{Kind: HostRuntimeKindContainer, Source: "oci-runtime", Ownership: "observed", PID: 1234, ParentID: "package:1"},
	} {
		if err := validateContainerOwnership([]HostRuntimeObject{object}); err == nil {
			t.Fatalf("container ownership/source must be explicit and coherent: %+v", object)
		}
	}
	for _, object := range []HostRuntimeObject{
		{Kind: HostRuntimeKindContainer, Source: "xallet-runtime", Ownership: "managed"},
		{Kind: HostRuntimeKindContainer, Source: "oci-runtime", Ownership: "observed"},
	} {
		if err := validateContainerOwnership([]HostRuntimeObject{object}); err != nil {
			t.Fatalf("explicit container observation must be valid: %+v err=%v", object, err)
		}
	}
}

func TestKnownManagedContainerIDsUsesPersistedPocketRuntimeState(t *testing.T) {
	store := &Store{pocketRuntimes: map[string]PocketRuntimeRecord{
		"application": {Loads: []Load{
			{EngineID: EngineDocker, EngineNativeID: "docker-managed"},
			{EngineID: EnginePodman, EngineNativeID: "podman-managed"},
			{EngineID: EnginePodman},
		}},
	}}
	managed := knownManagedContainerIDs(store)
	if !managed[EngineDocker]["docker-managed"] || !managed[EnginePodman]["podman-managed"] || len(managed[EnginePodman]) != 1 {
		t.Fatalf("persisted Pocket runtime state must retain managed engine identities: %+v", managed)
	}
}

func TestKnownPocketContainerRemainsManagedWhenLabelListingFails(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatal(err)
	}
	if _, err := control.PublishLocalRuntimeInventory([]EngineInventory{{EngineID: EnginePodman, Available: true, Health: "healthy"}}); err != nil {
		t.Fatal(err)
	}
	nativeID := "aabbccddeeff00112233445566778899"
	store.mu.Lock()
	store.pocketRuntimes["application"] = PocketRuntimeRecord{ID: "application", Loads: []Load{{EngineID: EnginePodman, EngineNativeID: nativeID}}}
	store.mu.Unlock()
	operations := []string{}
	engine := &fakeContainerEngine{id: EnginePodman, mu: &sync.Mutex{}, ops: &operations, inspect: map[string]EngineInstanceState{
		nativeID: {Exists: true, Running: true, Status: "running", Healthy: true, Health: "healthy"},
	}}
	observed, err := control.ObserveLocalOCIResources(context.Background(), NewContainerEngineRegistry(failedManagedListingEngine{ContainerEngine: engine, observedContainerIDs: []string{nativeID}}))
	if err != nil {
		t.Fatal(err)
	}
	for _, object := range observed.Computer.Objects {
		if object.Kind == HostRuntimeKindContainer && object.ID == managedContainerObservationID(EnginePodman, nativeID) && object.Ownership == "managed" && object.Source == "xallet-runtime" {
			return
		}
	}
	t.Fatalf("persisted Pocket container must remain managed after label lookup failure: %+v", observed.Computer.Objects)
}

func TestRuntimeInventoryRejectsPersistedAmbiguousContainerOwnership(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatal(err)
	}
	inventory, err := control.PublishLocalRuntimeInventory(nil)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal([]HostRuntimeObject{{Kind: HostRuntimeKindContainer, Source: "xallet-runtime"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := control.db.Exec(`UPDATE host_runtime_inventories SET objects=? WHERE node_id=?`, string(payload), inventory.NodeID); err != nil {
		t.Fatal(err)
	}
	if _, err := control.GetHostRuntimeInventory(inventory.NodeID); err == nil {
		t.Fatal("persisted inventory with implicit container ownership must be rejected")
	}
}

func TestContainerResourceStatParsing(t *testing.T) {
	if cpu := containerCPUPercent(map[string]string{"CPU %": "3.25%"}); cpu != 3.25 {
		t.Fatalf("CPU percent = %v", cpu)
	}
	if memory := containerMemoryBytes(map[string]string{"MemUsage": "512KiB / 1GiB"}); memory != 512*1024 {
		t.Fatalf("memory bytes = %d", memory)
	}
	if _, ok := parseContainerMemoryBytes("not-a-size"); ok {
		t.Fatal("invalid memory text must not parse")
	}
}

func TestComputerHealthKeepsPressureUnknownWhenAnActiveContainerHasNoMetricSample(t *testing.T) {
	now := time.Now().UTC()
	health := summarizeComputerHealth(HostRuntimeInventory{
		ObservedAt: now,
		Computer:   Computer{OCIResourceObservation: ComputerOCIResourceObservation{Complete: true, ContainerComplete: true, NetworkComplete: true, VolumeComplete: true, ObservedAt: now}},
		Objects:    []HostRuntimeObject{{Kind: HostRuntimeKindContainer, Source: "oci-runtime", Ownership: "observed", Status: "running"}},
	}, now)
	if health.ResourcePressureKnown || health.ResourcePressureReason != "one or more running Containers have incomplete CPU or memory metrics" {
		t.Fatalf("running Container without a metric sample must leave pressure unknown: %+v", health)
	}
}

func TestComputerHealthKeepsPressureUnknownWhenAnActiveContainerHasPartialMetricSample(t *testing.T) {
	now := time.Now().UTC()
	for _, object := range []HostRuntimeObject{
		{Kind: HostRuntimeKindContainer, Source: "oci-runtime", Ownership: "observed", Status: "running", CPUPercent: 50, CPUObserved: true},
		{Kind: HostRuntimeKindContainer, Source: "oci-runtime", Ownership: "observed", Status: "running", MemoryBytes: 64 * 1024 * 1024, MemoryObserved: true},
	} {
		health := summarizeComputerHealth(HostRuntimeInventory{
			ObservedAt: now,
			Computer:   Computer{OCIResourceObservation: ComputerOCIResourceObservation{Complete: true, ContainerComplete: true, NetworkComplete: true, VolumeComplete: true, ObservedAt: now}},
			Objects:    []HostRuntimeObject{object},
		}, now)
		if health.ResourcePressureKnown || health.ResourcePressureReason != "one or more running Containers have incomplete CPU or memory metrics" {
			t.Fatalf("partial Container metric sample must leave pressure unknown: object=%+v health=%+v", object, health)
		}
	}
}

func TestComputerHealthUsesCompleteContainerScanWhenOtherOCIResourceClassesAreUnavailable(t *testing.T) {
	now := time.Now().UTC()
	health := summarizeComputerHealth(HostRuntimeInventory{
		ObservedAt: now,
		Computer: Computer{OCIResourceObservation: ComputerOCIResourceObservation{
			Complete: false, ContainerComplete: true, NetworkComplete: false, VolumeComplete: false, ObservedAt: now,
		}},
		Objects: []HostRuntimeObject{{
			Kind: HostRuntimeKindContainer, Source: "oci-runtime", Ownership: "observed", Status: "running",
			CPUPercent: 20, MemoryBytes: 64 * 1024 * 1024, CPUObserved: true, MemoryObserved: true,
		}},
	}, now)
	if !health.ResourcePressureKnown || health.ResourcePressureReason != "" {
		t.Fatalf("complete Container telemetry must remain usable when network/volume observation is unavailable: %+v", health)
	}
}

func TestComputerHealthKeepsPressureUnknownWhenContainerScanIsStale(t *testing.T) {
	now := time.Now().UTC()
	health := summarizeComputerHealth(HostRuntimeInventory{
		ObservedAt: now,
		Computer: Computer{OCIResourceObservation: ComputerOCIResourceObservation{
			Complete: true, ContainerComplete: true, NetworkComplete: true, VolumeComplete: true, ObservedAt: now.Add(-runtimeInventoryFreshness - time.Second),
		}},
		Objects: []HostRuntimeObject{{
			Kind: HostRuntimeKindContainer, Source: "oci-runtime", Ownership: "observed",
			Status: "running", CPUPercent: 50, CPUObserved: true, MemoryObserved: true,
		}},
	}, now)
	if health.ResourcePressureKnown || health.ResourcePressureReason != "OCI resource observation is stale" {
		t.Fatalf("stale Container scan must not supply placement pressure: %+v", health)
	}
}

func TestTimedOutContainerObservationIsNotReportedComplete(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatal(err)
	}
	if _, err := control.PublishLocalRuntimeInventory([]EngineInventory{{EngineID: EngineDocker, Available: true, Health: "healthy"}}); err != nil {
		t.Fatal(err)
	}
	base := &fakeContainerEngine{id: EngineDocker, mu: &sync.Mutex{}, ops: &[]string{}, inspect: map[string]EngineInstanceState{}}
	registry := NewContainerEngineRegistry(blockingInspectContainerEngine{ContainerEngine: base, observedContainerIDs: []string{"native-id"}})
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	observed, err := control.ObserveLocalOCIResources(ctx, registry)
	if err != nil {
		t.Fatal(err)
	}
	if observed.Computer.OCIResourceObservation.Complete || observed.Computer.OCIResourceObservation.ContainerComplete || observed.Computer.Health.ResourcePressureKnown || observed.Computer.Health.ResourcePressureReason != "OCI Container observation is incomplete" {
		t.Fatalf("timed-out scan must not report complete resource pressure: %+v", observed.Computer)
	}
	if status := containerScanStatus(observed.Computer.OCIResourceObservation, EngineDocker); status != "timed-out" {
		t.Fatalf("timed-out scan must identify the affected runtime without raw error output, got %q", status)
	}
}

func TestContainerObservationReportsUnsupportedAndPartialEngineScans(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatal(err)
	}
	if _, err := control.PublishLocalRuntimeInventory([]EngineInventory{{EngineID: EngineDocker, Available: true, Health: "healthy"}}); err != nil {
		t.Fatal(err)
	}
	base := &fakeContainerEngine{id: EngineDocker, mu: &sync.Mutex{}, ops: &[]string{}, inspect: map[string]EngineInstanceState{}}
	unsupported, err := control.ObserveLocalOCIResources(context.Background(), NewContainerEngineRegistry(base))
	if err != nil {
		t.Fatal(err)
	}
	if unsupported.Computer.OCIResourceObservation.Complete || containerScanStatus(unsupported.Computer.OCIResourceObservation, EngineDocker) != "unsupported" {
		t.Fatalf("missing all-container observer must be explicit and incomplete: %+v", unsupported.Computer.OCIResourceObservation)
	}

	base.fail = map[string]error{"inspect": errors.New("private engine socket detail")}
	partial, err := control.ObserveLocalOCIResources(context.Background(), NewContainerEngineRegistry(listedManagedContainerEngine{
		ContainerEngine: base, observedContainerIDs: []string{"private-native-id"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if partial.Computer.OCIResourceObservation.Complete || containerScanStatus(partial.Computer.OCIResourceObservation, EngineDocker) != "partial" {
		t.Fatalf("failed Container inspection must mark only that runtime scan partial: %+v", partial.Computer.OCIResourceObservation)
	}
	if payload, _ := json.Marshal(partial.Computer.OCIResourceObservation); strings.Contains(string(payload), "private-native-id") || strings.Contains(string(payload), "socket detail") {
		t.Fatalf("container scan diagnostics leaked private engine data: %s", payload)
	}
}

func containerScanStatus(observation ComputerOCIResourceObservation, engineID EngineID) string {
	for _, engine := range observation.Engines {
		if engine.EngineID == engineID {
			return engine.ContainerStatus
		}
	}
	return ""
}

func TestContainerResourceUsageDoesNotTreatMissingStatsAsZeroPressure(t *testing.T) {
	operations := []string{}
	engine := &fakeContainerEngine{id: EnginePodman, mu: &sync.Mutex{}, ops: &operations, inspect: map[string]EngineInstanceState{}}
	if cpu, memory, cpuObserved, memoryObserved := containerResourceUsage(context.Background(), engine, "missing", true); cpu != 0 || memory != 0 || cpuObserved || memoryObserved {
		t.Fatalf("engine without stats support must report unknown metrics, got cpu=%v memory=%d cpuObserved=%t memoryObserved=%t", cpu, memory, cpuObserved, memoryObserved)
	}
	engineWithEmptyStats := listedManagedContainerEngine{ContainerEngine: engine, stats: map[string]string{}}
	if cpu, memory, cpuObserved, memoryObserved := containerResourceUsage(context.Background(), engineWithEmptyStats, "missing", true); cpu != 0 || memory != 0 || cpuObserved || memoryObserved {
		t.Fatalf("empty stats must report unknown metrics, got cpu=%v memory=%d cpuObserved=%t memoryObserved=%t", cpu, memory, cpuObserved, memoryObserved)
	}
	for _, stats := range []map[string]string{
		{"CPUPerc": "3.25%"},
		{"MemUsage": "512KiB / 1GiB"},
	} {
		reader := listedManagedContainerEngine{ContainerEngine: engine, stats: stats}
		_, _, cpuObserved, memoryObserved := containerResourceUsage(context.Background(), reader, "partial", true)
		if cpuObserved == memoryObserved {
			t.Fatalf("partial stats must retain their observed dimension: stats=%+v cpuObserved=%t memoryObserved=%t", stats, cpuObserved, memoryObserved)
		}
	}
}

func TestComputerHealthSummarizesFreshRuntimeAndContainerState(t *testing.T) {
	now := time.Now().UTC()
	health := summarizeComputerHealth(HostRuntimeInventory{
		ObservedAt: now,
		Computer:   Computer{OCIResourceObservation: ComputerOCIResourceObservation{Complete: true, ContainerComplete: true, NetworkComplete: true, VolumeComplete: true, ObservedAt: now}},
		Engines:    []EngineInventory{{EngineID: EnginePodman, Available: true, Health: "unhealthy", Capabilities: []string{"container.metrics"}}},
		Objects:    []HostRuntimeObject{{Kind: HostRuntimeKindContainer, Source: "xallet-runtime", Ownership: "managed", Health: "unhealthy", CPUPercent: 8.5, MemoryBytes: 64 * 1024 * 1024, CPUObserved: true, MemoryObserved: true}},
	}, now)
	if health.Status != "degraded" || !health.InventoryFresh || health.AvailableRuntimeCount != 1 || health.ReadyRuntimeCount != 0 || health.PlacementReady || len(health.PlacementReasons) != 1 || health.ManagedContainerCount != 1 || health.UnhealthyContainerCount != 1 || !health.ManagedCPUMetricsObserved || !health.ManagedMemoryMetricsObserved || health.ManagedCPUPercent != 8.5 || health.ManagedMemoryBytes != 64*1024*1024 || len(health.Reasons) != 2 {
		t.Fatalf("unexpected Computer health summary: %+v", health)
	}
	placementReady := summarizeComputerHealth(HostRuntimeInventory{ObservedAt: now, Engines: []EngineInventory{{EngineID: EnginePodman, Available: true, Health: "healthy"}}}, now)
	if placementReady.ReadyRuntimeCount != 1 || !placementReady.PlacementReady || len(placementReady.PlacementReasons) != 0 {
		t.Fatalf("healthy OCI runtime must be ready for placement: %+v", placementReady)
	}
	unknownRuntime := summarizeComputerHealth(HostRuntimeInventory{ObservedAt: now, Engines: []EngineInventory{{EngineID: EnginePodman, Available: true}}}, now)
	if unknownRuntime.Status != "degraded" || unknownRuntime.ReadyRuntimeCount != 0 || unknownRuntime.PlacementReady || len(unknownRuntime.Reasons) != 1 || unknownRuntime.Reasons[0] != "OCI runtime podman is unknown" {
		t.Fatalf("runtime with unknown health must block placement: %+v", unknownRuntime)
	}
	stale := summarizeComputerHealth(HostRuntimeInventory{ObservedAt: now.Add(-runtimeInventoryFreshness - time.Second)}, now)
	if stale.Status != "stale" || stale.InventoryFresh || stale.PlacementReady || len(stale.Reasons) != 1 || len(stale.PlacementReasons) != 1 {
		t.Fatalf("unexpected stale Computer health summary: %+v", stale)
	}
	noRuntime := summarizeComputerHealth(HostRuntimeInventory{ObservedAt: now}, now)
	if noRuntime.PlacementReady || len(noRuntime.PlacementReasons) != 1 || noRuntime.PlacementReasons[0] != "no OCI runtime is available for new placement" {
		t.Fatalf("missing OCI runtime must explain placement block: %+v", noRuntime)
	}
}

func TestSupervisorRefreshesComputerMonitorDuringReconciliation(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	defer store.ControlPlane().Close()
	if _, err := store.ControlPlane().PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatalf("put entity: %v", err)
	}
	ops := []string{}
	engine := &fakeContainerEngine{
		id: EnginePodman, mu: &sync.Mutex{}, ops: &ops,
		inspect: map[string]EngineInstanceState{"native-id": {Exists: true, Running: true, Status: "running", Health: "healthy"}},
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetOCIRuntime(
		NewEngineRegistry(computerMonitorProbe{inventory: EngineInventory{EngineID: EnginePodman, Available: true, Health: "healthy"}}),
		NewContainerEngineRegistry(listedManagedContainerEngine{ContainerEngine: engine, containerIDs: []string{"native-id"}}),
	)
	if err := supervisor.refreshLocalComputerInventory(context.Background()); err != nil {
		t.Fatalf("refresh Computer monitor: %v", err)
	}
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatalf("local identity: %v", err)
	}
	inventory, err := store.ControlPlane().GetHostRuntimeInventory(identity.NodeID)
	if err != nil || inventory.Computer.Health.Status != "healthy" || len(managedContainerObjects(inventory.Computer.Objects)) != 1 {
		t.Fatalf("expected refreshed Computer monitor, inventory=%+v err=%v", inventory.Computer, err)
	}
}

func TestComputerHealthTransitionIsAuditedOnlyWhenStatusChanges(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatalf("put entity: %v", err)
	}
	control.recordComputerHealthTransition("entity-main", "node-1", ComputerHealth{Status: "healthy"}, ComputerHealth{Status: "degraded", Reasons: []string{"OCI runtime podman is unhealthy"}})
	control.recordComputerHealthTransition("entity-main", "node-1", ComputerHealth{Status: "degraded"}, ComputerHealth{Status: "degraded", Reasons: []string{"unchanged"}})
	entries, err := control.ListAudit()
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	changes := 0
	for _, entry := range entries {
		if entry.Kind == "COMPUTER_HEALTH_CHANGED" {
			changes++
		}
	}
	if changes != 1 {
		t.Fatalf("expected exactly one Computer health transition audit, got %+v", entries)
	}
}

func TestComputerHealthTransitionAuditsPlacementReadinessChange(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatal(err)
	}
	control.recordComputerHealthTransition("entity-main", "node-1", ComputerHealth{Status: "healthy", PlacementReady: true}, ComputerHealth{Status: "healthy", PlacementReady: false})
	entries, err := control.ListAudit()
	if err != nil {
		t.Fatal(err)
	}
	changes := 0
	for _, entry := range entries {
		if entry.Kind == "COMPUTER_HEALTH_CHANGED" {
			changes++
		}
	}
	if changes != 1 {
		t.Fatalf("expected placement readiness transition audit, got %+v", entries)
	}
}

func managedContainerObjects(values []HostRuntimeObject) []HostRuntimeObject {
	objects := []HostRuntimeObject{}
	for _, value := range values {
		if value.Kind == HostRuntimeKindContainer && value.Source == "xallet-runtime" {
			objects = append(objects, value)
		}
	}
	return objects
}
