package runtime

import "testing"

func TestDistributedPocketMaterializesPortableContainerItemLoads(t *testing.T) {
	input, err := ParsePocketYAML([]byte(`
apiVersion: xallet.io/v1alpha1
kind: Pocket
metadata:
  name: distributed-api
spec:
  composition:
    domain: distributed-api.xt
    placement:
      strategy: distributed
  items:
    - id: api
      kind: container
      image: example/api:1
      command: [serve]
      environment:
        API_MODE: production
      engine:
        prefer: [podman]
      endpoints:
        http:
          target: 8080
          protocol: http
          visibility: entity
`))
	if err != nil {
		t.Fatalf("parse distributed Pocket: %v", err)
	}
	store := NewStore(HostDesktop, NewCatalog(nil))
	pocket, err := store.UpsertPocket(input)
	if err != nil {
		t.Fatalf("store distributed Pocket: %v", err)
	}
	if len(pocket.Items) != 1 || len(pocket.Items[0].LoadIDs) != 1 {
		t.Fatalf("distributed container Item must materialize one Load: %#v", pocket)
	}
	load, found := store.GetRuntimeManifest(pocket.Items[0].LoadIDs[0])
	if !found || load.ItemID != "api" {
		t.Fatalf("distributed container Load manifest is missing or unbound: %#v", load)
	}
	driver := driverForPocketItem(pocket.Items[0])
	if driver.Kind != DriverOCI || driver.Image != "example/api:1" || len(driver.Args) != 1 || driver.Args[0] != "serve" || driver.Environment["API_MODE"] != "production" || driver.Engine.Prefer[0] != EnginePodman || driver.Endpoints["http"].Target != 8080 {
		t.Fatalf("direct container contract did not survive materialization: %#v", driver)
	}
	if _, composed, err := pocketCompositionSpec(pocket); err != nil || composed {
		t.Fatalf("distributed Pocket must not compile to one local composition: composed=%t err=%v", composed, err)
	}
}

func TestPocketCompositionCompilesContainerItems(t *testing.T) {
	input, err := ParsePocketYAML([]byte(`
apiVersion: xallet.io/v1alpha1
kind: Pocket
metadata:
  name: mixed-runtime-demo
spec:
  composition:
    mode: strict
    domain: mixed-runtime-demo.xt
    placement:
      strategy: prefer-local
  items:
    - id: api
      kind: container
      image: example/api:1
      environment:
        API_MODE: production
      dependsOn:
        database:
          condition: service_healthy
      engine:
        prefer: [docker]
      endpoints:
        http:
          target: 8080
          protocol: http
          visibility: application
    - id: database
      kind: container
      image: postgres:18
      engine:
        pin: apple-container
`))
	if err != nil {
		t.Fatalf("parse Pocket composition: %v", err)
	}
	store := NewStore(HostDesktop, NewCatalog(nil))
	pocket, err := store.UpsertPocket(input)
	if err != nil {
		t.Fatalf("store Pocket composition: %v", err)
	}
	spec, composed, err := pocketCompositionSpec(pocket)
	if err != nil {
		t.Fatalf("compile Pocket composition: %v", err)
	}
	if !composed || spec.Name != pocket.PocketID || spec.Extension.Domain != "mixed-runtime-demo.xt" {
		t.Fatalf("unexpected composition spec: %#v", spec)
	}
	api := spec.Items["api"]
	if api.Image != "example/api:1" || api.DependsOn["database"].Condition != "service_healthy" || api.Extension.Endpoints["http"].Target != 8080 {
		t.Fatalf("container Item fields were not compiled: %#v", api)
	}
	if spec.Items["database"].Extension.Engine.Pin != EngineAppleContainer {
		t.Fatalf("expected database engine placement, got %#v", spec.Items["database"].Extension.Engine)
	}
	plan, err := (PocketPlanner{}).Plan(spec, testEngineInventories())
	if err != nil {
		t.Fatalf("plan Pocket composition: %v", err)
	}
	if _, err := store.SavePocket(spec, plan); err != nil {
		t.Fatalf("save Pocket composition: %v", err)
	}
	if err := store.BindCompositionPocket(pocket.PocketID, spec.Name); err != nil {
		t.Fatalf("bind Pocket composition: %v", err)
	}
	// Saving the same internal plan again must keep the user Pocket's Items;
	// controller engine groups are not a second public Pocket model.
	if _, err := store.SavePocket(spec, plan); err != nil {
		t.Fatalf("save updated Pocket composition: %v", err)
	}
	if err := store.BindCompositionPocket(pocket.PocketID, spec.Name); err != nil {
		t.Fatalf("bind updated Pocket composition: %v", err)
	}
	bound, found := store.GetPocketRecord(pocket.PocketID)
	if !found || len(bound.Items) != 2 || len(bound.Items[0].LoadIDs) == 0 || bound.ApplicationID != spec.Name {
		t.Fatalf("expected one bound public Pocket with Item Loads, got %#v", bound)
	}
}

func TestPocketCompositionCarriesRolloutPolicy(t *testing.T) {
	input, err := ParsePocketYAML([]byte(`
apiVersion: xallet.io/v1alpha1
kind: Pocket
metadata:
  name: rollout-demo
spec:
  composition:
    rollout:
      strategy: rolling
      progressDeadlineSeconds: 42
      maxSurge: 0
      maxUnavailable: 1
  items:
    - id: api
      kind: container
      image: example/api:1
`))
	if err != nil {
		t.Fatalf("parse rollout policy: %v", err)
	}
	store := NewStore(HostDesktop, NewCatalog(nil))
	pocket, err := store.UpsertPocket(input)
	if err != nil {
		t.Fatalf("store rollout policy: %v", err)
	}
	spec, composed, err := pocketCompositionSpec(pocket)
	if err != nil || !composed {
		t.Fatalf("compile rollout policy: composed=%t err=%v", composed, err)
	}
	if spec.Extension.Rollout.Strategy != DefaultPocketRolloutStrategy || spec.Extension.Rollout.ProgressDeadlineSeconds != 42 || spec.Extension.Rollout.MaxSurge == nil || *spec.Extension.Rollout.MaxSurge != 0 || spec.Extension.Rollout.MaxUnavailable == nil || *spec.Extension.Rollout.MaxUnavailable != 1 {
		t.Fatalf("rollout policy was not carried into controller spec: %#v", spec.Extension.Rollout)
	}
}

func TestPocketCompositionRejectsUnsupportedRolloutStrategy(t *testing.T) {
	input, err := ParsePocketYAML([]byte(`
apiVersion: xallet.io/v1alpha1
kind: Pocket
metadata:
  name: invalid-rollout
spec:
  composition:
    rollout:
      strategy: recreate
  items:
    - id: api
      kind: container
      image: example/api:1
`))
	if err != nil {
		t.Fatalf("parse rollout policy: %v", err)
	}
	_, err = NewStore(HostDesktop, NewCatalog(nil)).UpsertPocket(input)
	if err == nil || err.Error() != "pocket composition rollout strategy must be rolling" {
		t.Fatalf("expected unsupported rollout strategy error, got %v", err)
	}
}

func TestPocketCompositionRejectsNonContainerItems(t *testing.T) {
	pocket := PocketRecord{PocketID: "11111111-1111-4111-8111-111111111111", Composition: &PocketComposition{}, Items: []PocketItem{{ID: "worker", Kind: PocketItemWorker}}}
	_, composed, err := pocketCompositionSpec(pocket)
	if !composed || err == nil {
		t.Fatalf("expected composition validation error, composed=%t err=%v", composed, err)
	}
}

func TestCoreItemsLowerItemUsesForContainerComposition(t *testing.T) {
	input, err := ParsePocketYAML([]byte(`
apiVersion: xallet.io/v1alpha1
kind: Pocket
metadata:
  name: core-backed-container
spec:
  composition: {}
  items:
    - id: private
      group: core
      kind: network
      mode: private
    - id: profile
      group: core
      kind: storage
      class: local-durable
      lifecycle: retain
    - id: browser
      kind: container
      image: example/browser:1
      uses:
        network: private
        storage:
          - ref: profile
            mount: /data/profile
`))
	if err != nil {
		t.Fatalf("parse Core-backed composition: %v", err)
	}
	store := NewStore(HostDesktop, NewCatalog(nil))
	pocket, err := store.UpsertPocket(input)
	if err != nil {
		t.Fatalf("store Core-backed composition: %v", err)
	}
	spec, composed, err := pocketCompositionSpec(pocket)
	if err != nil || !composed {
		t.Fatalf("compile Core-backed composition: composed=%t err=%v", composed, err)
	}
	if network := spec.Networks["private"]; !network.Internal || network.Scope != "engine-local" {
		t.Fatalf("unexpected lowered network: %#v", network)
	}
	if volume := spec.Volumes["profile"]; volume.Driver != "xallet-local" || volume.Scope != "host" || volume.Lifecycle != "retain" {
		t.Fatalf("unexpected lowered storage: %#v", volume)
	}
	item := spec.Items["browser"]
	if len(item.Networks) != 1 || item.Networks[0] != "private" || len(item.Mounts) != 1 || item.Mounts[0].Volume != "profile" {
		t.Fatalf("Core uses were not attached to Item: %#v", item)
	}
}

func TestCoreItemsLowerTransferAndExternalStorageContracts(t *testing.T) {
	input, err := ParsePocketYAML([]byte(`
apiVersion: xallet.io/v1alpha1
kind: Pocket
metadata:
  name: storage-contracts
spec:
  composition: {}
  items:
    - id: portable
      kind: storage
      class: transferable-local
    - id: external-data
      kind: storage
      class: external
      provider: s3
      reference: entity-storage/team-data
    - id: worker
      kind: container
      image: example/worker:1
      uses:
        storage:
          - ref: portable
            mount: /portable
          - ref: external-data
            mount: /external
`))
	if err != nil {
		t.Fatalf("parse storage contracts: %v", err)
	}
	pocket, err := NewStore(HostDesktop, NewCatalog(nil)).UpsertPocket(input)
	if err != nil {
		t.Fatalf("store storage contracts: %v", err)
	}
	spec, composed, err := pocketCompositionSpec(pocket)
	if err != nil || !composed {
		t.Fatalf("compile storage contracts: composed=%t err=%v", composed, err)
	}
	if volume := spec.Volumes["portable"]; volume.Driver != "xallet-local" || volume.Scope != "host" || volume.Transfer != "snapshot" {
		t.Fatalf("unexpected transferable-local volume: %#v", volume)
	}
	if volume := spec.Volumes["external-data"]; volume.Driver != "external" || volume.Scope != "provider" || volume.Provider != "s3" || volume.Reference != "entity-storage/team-data" {
		t.Fatalf("unexpected external volume: %#v", volume)
	}
}
