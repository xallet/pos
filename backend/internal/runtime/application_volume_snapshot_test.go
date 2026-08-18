package runtime

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func snapshotTestVolume(t *testing.T) (*Store, *PocketController, PocketVolumeRecord) {
	t.Helper()
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	spec := PocketSpec{
		Name: "snapshot-pocket",
		Volumes: map[string]PocketVolumeSpec{
			"data": {Driver: "xallet-local", Scope: "host", Transfer: "snapshot", Lifecycle: "retain"},
		},
		Items: map[string]PocketItem{"worker": {Image: "example/worker:1"}},
	}
	plan := PocketPlan{PocketID: spec.Name, Volumes: []PlannedVolume{{ID: "data", Driver: "xallet-local", Scope: "host", Transfer: "snapshot", Access: "single-writer", Lifecycle: "retain"}}}
	record, err := store.SavePocket(spec, plan)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetPocketRuntime(record.ID, PocketStopped, []Load{}, ""); err != nil {
		t.Fatal(err)
	}
	controller := NewPocketController(store, nil)
	controller.SetRoot(t.TempDir())
	return store, controller, record.Volumes[0]
}

func TestTransferableLocalVolumeSnapshotExportsAndRestoresStoppedData(t *testing.T) {
	_, controller, volume := snapshotTestVolume(t)
	path := controller.pocketVolumePath(volume.ID)
	if err := os.MkdirAll(filepath.Join(path, "nested"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "nested", "data.txt"), []byte("snapshot content"), 0o600); err != nil {
		t.Fatal(err)
	}
	snapshot, err := controller.CreateVolumeSnapshot(context.Background(), volume.ID)
	if err != nil {
		t.Fatalf("create snapshot: %v", err)
	}
	if snapshot.ID == "" || snapshot.VolumeID != volume.ID || snapshot.SizeBytes == 0 || len(snapshot.SHA256) != 64 {
		t.Fatalf("unexpected snapshot metadata: %+v", snapshot)
	}
	if _, err := os.Stat(controller.volumeSnapshotPath(snapshot.ID)); err != nil {
		t.Fatalf("snapshot artifact was not created: %v", err)
	}
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	if _, err := controller.RestoreVolumeSnapshot(context.Background(), volume.ID, snapshot.ID); err != nil {
		t.Fatalf("restore snapshot: %v", err)
	}
	value, err := os.ReadFile(filepath.Join(path, "nested", "data.txt"))
	if err != nil || string(value) != "snapshot content" {
		t.Fatalf("restored content = %q, err=%v", value, err)
	}
	snapshots, err := controller.VolumeSnapshots(volume.ID)
	if err != nil || len(snapshots) != 1 || snapshots[0].ID != snapshot.ID {
		t.Fatalf("snapshot metadata was not durable: %+v err=%v", snapshots, err)
	}
	if _, err := controller.DeleteVolume(context.Background(), volume.ID); err != nil {
		t.Fatalf("delete snapshotted volume: %v", err)
	}
	if _, err := os.Stat(controller.volumeSnapshotPath(snapshot.ID)); !os.IsNotExist(err) {
		t.Fatalf("snapshot artifact survived volume deletion: %v", err)
	}
}

func TestTransferableLocalVolumeSnapshotRefusesActiveOrNonEmptyRestore(t *testing.T) {
	store, controller, volume := snapshotTestVolume(t)
	path := controller.pocketVolumePath(volume.ID)
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "data.txt"), []byte("first"), 0o600); err != nil {
		t.Fatal(err)
	}
	snapshot, err := controller.CreateVolumeSnapshot(context.Background(), volume.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := controller.RestoreVolumeSnapshot(context.Background(), volume.ID, snapshot.ID); err == nil || !strings.Contains(err.Error(), "empty destination") {
		t.Fatalf("expected non-empty restore refusal, got %v", err)
	}
	if _, err := store.SetPocketRuntime("snapshot-pocket", PocketRunning, []Load{{ID: "load-1"}}, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := controller.CreateVolumeSnapshot(context.Background(), volume.ID); err == nil || !strings.Contains(err.Error(), "stop Pocket") {
		t.Fatalf("expected active Pocket snapshot refusal, got %v", err)
	}
}

func TestTransferableLocalVolumeSnapshotMetadataPersists(t *testing.T) {
	root := t.TempDir()
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(root, ".xallet", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	spec := PocketSpec{Name: "persistent-snapshot", Volumes: map[string]PocketVolumeSpec{
		"data": {Driver: "xallet-local", Scope: "host", Transfer: "snapshot", Lifecycle: "retain"},
	}, Items: map[string]PocketItem{"worker": {Image: "example/worker:1"}}}
	plan := PocketPlan{PocketID: spec.Name, Volumes: []PlannedVolume{{ID: "data", Driver: "xallet-local", Scope: "host", Transfer: "snapshot", Access: "single-writer", Lifecycle: "retain"}}}
	record, err := store.SavePocket(spec, plan)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetPocketRuntime(record.ID, PocketStopped, []Load{}, ""); err != nil {
		t.Fatal(err)
	}
	controller := NewPocketController(store, nil)
	controller.SetRoot(root)
	volume := record.Volumes[0]
	if err := os.MkdirAll(controller.pocketVolumePath(volume.ID), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(controller.pocketVolumePath(volume.ID), "data.txt"), []byte("persistent"), 0o600); err != nil {
		t.Fatal(err)
	}
	snapshot, err := controller.CreateVolumeSnapshot(context.Background(), volume.ID)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(root, ".xallet", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	restored, err := reopened.GetPocketVolume(volume.ID)
	if err != nil || len(restored.Snapshots) != 1 || restored.Snapshots[0].ID != snapshot.ID {
		t.Fatalf("snapshot metadata did not persist: %+v err=%v", restored, err)
	}
}

func TestSnapshotHandoffUsesTrustedTargetAndSignedNearbyReceiverIntent(t *testing.T) {
	store, controller, volume := snapshotTestVolume(t)
	path := controller.pocketVolumePath(volume.ID)
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "data.txt"), []byte("handoff"), 0o600); err != nil {
		t.Fatal(err)
	}
	snapshot, err := controller.CreateVolumeSnapshot(context.Background(), volume.ID)
	if err != nil {
		t.Fatal(err)
	}
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-handoff", DisplayName: "Handoff"}); err != nil {
		t.Fatal(err)
	}
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, node := range []NodeRecordInput{
		{NodeID: identity.NodeID, EntityID: "entity-handoff", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: identity.PublicKey, TrustLevel: NodeTrustTrusted, LastSeen: now},
		{NodeID: "target-computer", EntityID: "entity-handoff", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", TrustLevel: NodeTrustTrusted, LastSeen: now},
		{NodeID: "target-nearby", EntityID: "entity-handoff", PeerRole: PeerRoleLink, Placement: NodePlacementDevice, Platform: "desktop", TrustLevel: NodeTrustPaired, LastSeen: now},
	} {
		if _, err := store.UpsertNode(node); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := control.UpsertEndpoint("target-nearby", NodeEndpointInput{Capability: snapshotHandoffReceiverCapability, URL: "http://127.0.0.1:9444/receive"}); err != nil {
		t.Fatal(err)
	}
	handoff, err := controller.RequestVolumeSnapshotHandoff(context.Background(), volume.ID, snapshot.ID, PocketVolumeSnapshotHandoffInput{TargetComputerNodeID: "target-computer", ReceiverNodeID: "target-nearby"})
	if err != nil {
		t.Fatalf("request snapshot handoff: %v", err)
	}
	if handoff.Status != PocketVolumeSnapshotHandoffRequested || handoff.SourceComputerNodeID != identity.NodeID || handoff.TargetComputerNodeID != "target-computer" || handoff.ReceiverNodeID != "target-nearby" || handoff.Signature == "" || !handoff.ExpiresAt.After(handoff.CreatedAt) {
		t.Fatalf("unexpected handoff: %+v", handoff)
	}
	publicKey, err := base64.RawStdEncoding.DecodeString(identity.PublicKey)
	if err != nil || !ed25519.Verify(ed25519.PublicKey(publicKey), []byte(snapshotHandoffSigningPayload(snapshot, handoff)), mustDecodeSnapshotSignature(t, handoff.Signature)) {
		t.Fatalf("handoff signature is invalid: err=%v handoff=%+v", err, handoff)
	}
	handoffs, err := controller.VolumeSnapshotHandoffs(volume.ID, snapshot.ID)
	if err != nil || len(handoffs) != 1 || handoffs[0].ID != handoff.ID {
		t.Fatalf("handoff was not persisted: %+v err=%v", handoffs, err)
	}
	cancelled, err := controller.CancelVolumeSnapshotHandoff(context.Background(), volume.ID, snapshot.ID, handoff.ID)
	if err != nil || cancelled.Status != PocketVolumeSnapshotHandoffCancelled {
		t.Fatalf("cancel handoff: handoff=%+v err=%v", cancelled, err)
	}
	if _, err := controller.RequestVolumeSnapshotHandoff(context.Background(), volume.ID, snapshot.ID, PocketVolumeSnapshotHandoffInput{TargetComputerNodeID: "target-computer", ReceiverNodeID: "missing-receiver"}); err == nil || !strings.Contains(err.Error(), "node") {
		t.Fatalf("untrusted/missing receiver must be rejected, got %v", err)
	}
	supervisor := NewSupervisor(controller.root, HostDesktop, store, &fakeRunner{})
	supervisor.pocketController = controller
	server := NewServer(HostDesktop, NewCatalog(nil), store, supervisor)
	request := httptest.NewRequest(http.MethodPost, "/api/volumes/"+volume.ID+"/snapshots/"+snapshot.ID+"/handoffs", strings.NewReader(`{"targetComputerNodeId":"target-computer","receiverNodeId":"target-nearby"}`))
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("snapshot handoff API status %d: %s", response.Code, response.Body.String())
	}
	var viaAPI PocketVolumeSnapshotHandoff
	if err := json.NewDecoder(response.Body).Decode(&viaAPI); err != nil || viaAPI.ID == "" || viaAPI.Signature == "" {
		t.Fatalf("snapshot handoff API response=%+v err=%v", viaAPI, err)
	}
	record, err := store.GetPocketRuntime("snapshot-pocket")
	if err != nil {
		t.Fatal(err)
	}
	for volumeIndex := range record.Volumes {
		if record.Volumes[volumeIndex].ID != volume.ID {
			continue
		}
		for snapshotIndex := range record.Volumes[volumeIndex].Snapshots {
			if record.Volumes[volumeIndex].Snapshots[snapshotIndex].ID != snapshot.ID {
				continue
			}
			for handoffIndex := range record.Volumes[volumeIndex].Snapshots[snapshotIndex].Handoffs {
				if record.Volumes[volumeIndex].Snapshots[snapshotIndex].Handoffs[handoffIndex].ID == viaAPI.ID {
					record.Volumes[volumeIndex].Snapshots[snapshotIndex].Handoffs[handoffIndex].ExpiresAt = time.Now().UTC().Add(-time.Second)
				}
			}
		}
	}
	if _, err := store.SetPocketVolumes(record.ID, record.Volumes); err != nil {
		t.Fatal(err)
	}
	handoffs, err = controller.VolumeSnapshotHandoffs(volume.ID, snapshot.ID)
	if err != nil || len(handoffs) != 2 || handoffs[1].Status != PocketVolumeSnapshotHandoffExpired {
		t.Fatalf("expired handoff must be persisted as expired: %+v err=%v", handoffs, err)
	}
	audit, err := control.ListAudit()
	if err != nil {
		t.Fatal(err)
	}
	expiredAudited := false
	for _, entry := range audit {
		if entry.Kind == "APPLICATION_VOLUME_SNAPSHOT_HANDOFF_EXPIRED" && entry.ResourceID == volume.ID {
			expiredAudited = true
		}
	}
	if !expiredAudited {
		t.Fatalf("expired snapshot handoff was not audited: %+v", audit)
	}
	if err := os.Remove(controller.volumeSnapshotPath(snapshot.ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := controller.RequestVolumeSnapshotHandoff(context.Background(), volume.ID, snapshot.ID, PocketVolumeSnapshotHandoffInput{TargetComputerNodeID: "target-computer", ReceiverNodeID: "target-nearby"}); !errors.Is(err, ErrPocketVolumeSnapshotNotFound) {
		t.Fatalf("missing snapshot artifact must reject a handoff, got %v", err)
	}
}

func mustDecodeSnapshotSignature(t *testing.T, value string) []byte {
	t.Helper()
	decoded, err := base64.RawStdEncoding.DecodeString(value)
	if err != nil {
		t.Fatal(err)
	}
	return decoded
}

func TestVolumeSnapshotAPIExposesOnlyMetadata(t *testing.T) {
	store, controller, volume := snapshotTestVolume(t)
	path := controller.pocketVolumePath(volume.ID)
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "data.txt"), []byte("api snapshot"), 0o600); err != nil {
		t.Fatal(err)
	}
	supervisor := NewSupervisor(controller.root, HostDesktop, store, &fakeRunner{})
	supervisor.pocketController = controller
	server := NewServer(HostDesktop, NewCatalog(nil), store, supervisor)
	request := httptest.NewRequest(http.MethodPost, "/api/volumes/"+volume.ID+"/snapshots", nil)
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("snapshot API status %d: %s", response.Code, response.Body.String())
	}
	var snapshot PocketVolumeSnapshot
	if err := json.NewDecoder(response.Body).Decode(&snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.ID == "" || strings.Contains(response.Body.String(), controller.root) {
		t.Fatalf("snapshot API leaked path or missed metadata: %s", response.Body.String())
	}
	request = httptest.NewRequest(http.MethodGet, "/api/volumes/"+volume.ID+"/snapshots", nil)
	response = httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), snapshot.ID) {
		t.Fatalf("snapshot list API failed: %d %s", response.Code, response.Body.String())
	}
}
