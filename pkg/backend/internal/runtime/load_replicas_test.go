package runtime

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestScaleLoadPlacesUUIDReplicasOnDistinctHostsAndRestoresThem(t *testing.T) {
	parent := Manifest{
		ID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", ServiceID: "replicated-api",
		Hosts: map[HostKind]HostTarget{
			HostDesktop: {
				Enabled: true,
				Driver: &Driver{
					Kind: DriverOCI, Image: "example/replicated:1", Replicas: 4,
					Engine: EnginePlacement{Pin: EngineDocker},
				},
			},
		},
	}
	catalog := NewCatalog([]Manifest{parent})
	statePath := filepath.Join(t.TempDir(), ".xallet", "state.json")
	store, err := NewPersistentStore(HostDesktop, catalog, statePath)
	if err != nil {
		t.Fatal(err)
	}
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-1", DisplayName: "Entity"}); err != nil {
		t.Fatal(err)
	}
	identity, _ := store.LocalIdentity()
	hostIDs := []string{identity.NodeID, "host-b", "host-c"}
	for index, nodeID := range hostIDs {
		publicKey := ""
		if nodeID == identity.NodeID {
			publicKey = identity.PublicKey
		}
		_, err := store.UpsertNode(NodeRecordInput{
			NodeID: nodeID, EntityID: "entity-1",
			NodeKind: NodeKindHost, PeerRole: PeerRoleMain,
			Placement: NodePlacementDevice, Platform: "host",
			PublicKey: publicKey, TrustLevel: NodeTrustTrusted,
			LastSeen: time.Now().UTC().Add(time.Duration(index) * time.Millisecond),
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := control.applyHostRuntimeInventory(HostRuntimeInventory{
			NodeID: nodeID, EntityID: "entity-1",
			Engines:    []EngineInventory{{EngineID: EngineDocker, Available: true, Health: "healthy"}},
			ObservedAt: time.Now().UTC(),
		}); err != nil {
			t.Fatal(err)
		}
	}
	replicaSet, err := control.ScaleLoadAcrossHosts(
		parent, parent.Hosts[HostDesktop].Driver, 3,
	)
	if err != nil {
		t.Fatalf("scale load: %v", err)
	}
	if len(replicaSet.Members) != 3 {
		t.Fatalf("expected three replica members, got %+v", replicaSet)
	}
	if _, err := control.ScaleLoadAcrossHosts(parent, parent.Hosts[HostDesktop].Driver, 1); err == nil {
		t.Fatal("scale-down must not remove members before lifecycle retirement")
	}
	retired := []string{replicaSet.Members[1].LoadID, replicaSet.Members[2].LoadID}
	scaledDown, err := control.ScaleLoadAcrossHostsAfterRetirement(
		parent, parent.Hosts[HostDesktop].Driver, 1, retired,
	)
	if err != nil {
		t.Fatalf("scale-down after retirement: %v", err)
	}
	if len(scaledDown.Members) != 1 || scaledDown.Members[0].LoadID != replicaSet.Members[0].LoadID {
		t.Fatalf("unexpected scaled-down replica set: %+v", scaledDown)
	}
	targets := map[string]bool{}
	for _, member := range scaledDown.Members {
		if _, err := uuid.Parse(member.LoadID); err != nil {
			t.Fatalf("replica load id is not UUID: %s", member.LoadID)
		}
		if targets[member.Placement.TargetNodeID] {
			t.Fatalf("replicas were placed on the same host: %+v", replicaSet.Members)
		}
		targets[member.Placement.TargetNodeID] = true
		manifest, ok := store.GetRuntimeManifest(member.LoadID)
		if !ok {
			t.Fatalf("replica runtime manifest missing: %s", member.LoadID)
		}
		if manifest.Hosts[HostDesktop].Driver.Replicas != 1 {
			t.Fatalf("cross-host member must run one local replica: %+v", manifest)
		}
	}
	if err := control.Close(); err != nil {
		t.Fatal(err)
	}
	restarted, err := NewPersistentStore(HostDesktop, NewCatalog([]Manifest{parent}), statePath)
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.ControlPlane().Close()
	for _, member := range replicaSet.Members {
		if _, ok := restarted.GetRuntimeManifest(member.LoadID); !ok {
			t.Fatalf("replica manifest did not survive restart: %s", member.LoadID)
		}
	}
}
