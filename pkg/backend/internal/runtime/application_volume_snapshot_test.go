package runtime

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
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

func TestLinkStagedSnapshotImportsOnlyVerifiedMetadata(t *testing.T) {
	store, controller, volume := snapshotTestVolume(t)
	snapshotID := "550e8400-e29b-41d4-a716-446655440000"
	archive := controller.volumeSnapshotPath(snapshotID)
	if err := os.MkdirAll(filepath.Dir(archive), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(archive, []byte("link-staged archive"), 0o600); err != nil {
		t.Fatal(err)
	}
	size, digest, err := snapshotFileDigest(archive)
	if err != nil {
		t.Fatal(err)
	}
	input := PocketVolumeSnapshotImportInput{ID: snapshotID, VolumeManifestID: volume.ManifestID, SizeBytes: size, SHA256: digest}
	imported, err := controller.ImportVolumeSnapshot(context.Background(), volume.ID, input)
	if err != nil || imported.ID != snapshotID || imported.SHA256 != digest {
		t.Fatalf("imported snapshot=%+v err=%v", imported, err)
	}
	if retry, err := controller.ImportVolumeSnapshot(context.Background(), volume.ID, input); err != nil || retry.ID != snapshotID {
		t.Fatalf("import retry=%+v err=%v", retry, err)
	}
	wrong := input
	wrong.SHA256 = strings.Repeat("f", 64)
	if _, err := controller.ImportVolumeSnapshot(context.Background(), volume.ID, wrong); err == nil || !strings.Contains(err.Error(), "different archive") {
		t.Fatalf("mismatched duplicate import must be rejected, got %v", err)
	}

	supervisor := NewSupervisor(controller.root, HostDesktop, store, &fakeRunner{})
	supervisor.pocketController = controller
	server := NewServer(HostDesktop, NewCatalog(nil), store, supervisor)
	body, _ := json.Marshal(input)
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/volumes/"+volume.ID+"/snapshots/import", strings.NewReader(string(body))))
	if response.Code != http.StatusOK || strings.Contains(response.Body.String(), archive) {
		t.Fatalf("snapshot import API=%d %s", response.Code, response.Body.String())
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

func TestSnapshotHandoffRecordsOnlySignedReceiverReceipt(t *testing.T) {
	store, controller, volume := snapshotTestVolume(t)
	path := controller.pocketVolumePath(volume.ID)
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "data.txt"), []byte("receipt"), 0o600); err != nil {
		t.Fatal(err)
	}
	snapshot, err := controller.CreateVolumeSnapshot(context.Background(), volume.ID)
	if err != nil {
		t.Fatal(err)
	}
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-receipt", DisplayName: "Receipt"}); err != nil {
		t.Fatal(err)
	}
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	receiverPublic, receiverPrivate, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	targetPublic, targetPrivate, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, node := range []NodeRecordInput{
		{NodeID: identity.NodeID, EntityID: "entity-receipt", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: identity.PublicKey, TrustLevel: NodeTrustTrusted, LastSeen: now},
		{NodeID: "target-computer", EntityID: "entity-receipt", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", PublicKey: base64.RawStdEncoding.EncodeToString(targetPublic), TrustLevel: NodeTrustTrusted, LastSeen: now},
		{NodeID: "receiver-link", EntityID: "entity-receipt", PeerRole: PeerRoleLink, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: base64.RawStdEncoding.EncodeToString(receiverPublic), TrustLevel: NodeTrustPaired, LastSeen: now},
	} {
		if _, err := store.UpsertNode(node); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := control.UpsertEndpoint("receiver-link", NodeEndpointInput{Capability: snapshotHandoffReceiverCapability, URL: "http://127.0.0.1:9444/receive"}); err != nil {
		t.Fatal(err)
	}
	handoff, err := controller.RequestVolumeSnapshotHandoff(context.Background(), volume.ID, snapshot.ID, PocketVolumeSnapshotHandoffInput{TargetComputerNodeID: "target-computer", ReceiverNodeID: "receiver-link"})
	if err != nil {
		t.Fatal(err)
	}
	receivedAt := time.Now().UTC()
	receipt := PocketVolumeSnapshotHandoffReceipt{ReceiverNodeID: "receiver-link", ReceivedAt: receivedAt}
	receipt.Signature = base64.RawStdEncoding.EncodeToString(ed25519.Sign(receiverPrivate, []byte(snapshotHandoffReceiptSigningPayload(snapshot, handoff, receipt.ReceivedAt))))
	invalid := receipt
	invalid.Signature = base64.RawStdEncoding.EncodeToString(ed25519.Sign(receiverPrivate, []byte("wrong receipt")))
	if _, err := controller.ConfirmVolumeSnapshotHandoff(context.Background(), volume.ID, snapshot.ID, handoff.ID, invalid); err == nil || !strings.Contains(err.Error(), "signature") {
		t.Fatalf("invalid receiver signature must be rejected, got %v", err)
	}
	confirmed, err := controller.ConfirmVolumeSnapshotHandoff(context.Background(), volume.ID, snapshot.ID, handoff.ID, receipt)
	if err != nil || confirmed.Status != PocketVolumeSnapshotHandoffReceived || confirmed.ReceivedAt == nil || !confirmed.ReceivedAt.Equal(receivedAt) || confirmed.ReceiptSignature != receipt.Signature {
		t.Fatalf("signed receipt must be persisted: handoff=%+v err=%v", confirmed, err)
	}
	if repeated, err := controller.ConfirmVolumeSnapshotHandoff(context.Background(), volume.ID, snapshot.ID, handoff.ID, receipt); err != nil || repeated.Status != PocketVolumeSnapshotHandoffReceived {
		t.Fatalf("exact receipt retry must be idempotent: handoff=%+v err=%v", repeated, err)
	}
	if _, err := controller.CancelVolumeSnapshotHandoff(context.Background(), volume.ID, snapshot.ID, handoff.ID); err == nil || !strings.Contains(err.Error(), "cannot be cancelled") {
		t.Fatalf("received handoff must not be cancelled, got %v", err)
	}
	invalid.Signature = base64.RawStdEncoding.EncodeToString(ed25519.Sign(receiverPrivate, []byte("wrong receipt")))
	if _, err := controller.ConfirmVolumeSnapshotHandoff(context.Background(), volume.ID, snapshot.ID, handoff.ID, invalid); err == nil || !strings.Contains(err.Error(), "different receiver receipt") {
		t.Fatalf("different receipt retry must be rejected, got %v", err)
	}
	importedAt := time.Now().UTC()
	imported := PocketVolumeSnapshotHandoffAttestationInput{Stage: PocketVolumeSnapshotHandoffImported, ComputerNodeID: "target-computer", TargetVolumeID: volume.ID, OccurredAt: importedAt}
	imported.Signature = base64.RawStdEncoding.EncodeToString(ed25519.Sign(targetPrivate, []byte(snapshotHandoffAttestationSigningPayload(snapshot, confirmed, imported))))
	invalidImport := imported
	invalidImport.Signature = base64.RawStdEncoding.EncodeToString(ed25519.Sign(targetPrivate, []byte("wrong attestation")))
	if _, err := controller.AttestVolumeSnapshotHandoff(context.Background(), volume.ID, snapshot.ID, handoff.ID, invalidImport); err == nil || !strings.Contains(err.Error(), "signature") {
		t.Fatalf("invalid target attestation must be rejected, got %v", err)
	}
	confirmed, err = controller.AttestVolumeSnapshotHandoff(context.Background(), volume.ID, snapshot.ID, handoff.ID, imported)
	if err != nil || confirmed.Status != PocketVolumeSnapshotHandoffImported || len(confirmed.Attestations) != 1 || confirmed.Attestations[0].Stage != PocketVolumeSnapshotHandoffImported {
		t.Fatalf("import attestation must be persisted: handoff=%+v err=%v", confirmed, err)
	}
	if repeated, err := controller.AttestVolumeSnapshotHandoff(context.Background(), volume.ID, snapshot.ID, handoff.ID, imported); err != nil || repeated.Status != PocketVolumeSnapshotHandoffImported {
		t.Fatalf("exact import attestation retry must be idempotent: handoff=%+v err=%v", repeated, err)
	}
	supervisor := NewSupervisor(controller.root, HostDesktop, store, &fakeRunner{})
	supervisor.pocketController = controller
	server := NewServer(HostDesktop, NewCatalog(nil), store, supervisor)
	if err := server.RequireAdminToken("operator"); err != nil {
		t.Fatal(err)
	}
	restoredAt := time.Now().UTC()
	restored := PocketVolumeSnapshotHandoffAttestationInput{Stage: PocketVolumeSnapshotHandoffRestored, ComputerNodeID: "target-computer", TargetVolumeID: volume.ID, OccurredAt: restoredAt}
	restored.Signature = base64.RawStdEncoding.EncodeToString(ed25519.Sign(targetPrivate, []byte(snapshotHandoffAttestationSigningPayload(snapshot, confirmed, restored))))
	body, err := json.Marshal(restored)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/volumes/"+volume.ID+"/snapshots/"+snapshot.ID+"/handoffs/"+handoff.ID+"/attestations", strings.NewReader(string(body)))
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("signed target attestation callback must bypass admin token: %d %s", response.Code, response.Body.String())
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

func TestTargetComputerSignsSnapshotHandoffAttestation(t *testing.T) {
	store, control := newRoutingTestStore(t)
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	snapshot := PocketVolumeSnapshot{ID: "snapshot-1", VolumeID: "volume-1", ManifestID: "data", SizeBytes: 5, SHA256: strings.Repeat("a", 64)}
	handoff := PocketVolumeSnapshotHandoff{ID: "handoff-1", SnapshotID: snapshot.ID, Signature: "source-signature", SourceComputerNodeID: "source", TargetComputerNodeID: identity.NodeID, ReceiverNodeID: "receiver", ReceiptSignature: "receiver-signature"}
	attestation, err := control.SignVolumeSnapshotHandoffAttestation(snapshot, handoff, "78787878-7878-4787-8787-787878787878", PocketVolumeSnapshotHandoffImported, now)
	if err != nil {
		t.Fatal(err)
	}
	publicKey, err := base64.RawStdEncoding.DecodeString(identity.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	signature, _ := base64.RawStdEncoding.DecodeString(attestation.Signature)
	if attestation.ComputerNodeID != identity.NodeID || attestation.TargetVolumeID != "78787878-7878-4787-8787-787878787878" || !ed25519.Verify(ed25519.PublicKey(publicKey), []byte(snapshotHandoffAttestationSigningPayload(snapshot, handoff, attestation)), signature) {
		t.Fatalf("invalid target attestation: %+v", attestation)
	}
	wrongTarget := handoff
	wrongTarget.TargetComputerNodeID = "other-computer"
	if _, err := control.SignVolumeSnapshotHandoffAttestation(snapshot, wrongTarget, "78787878-7878-4787-8787-787878787878", PocketVolumeSnapshotHandoffImported, now); err == nil {
		t.Fatal("local Computer must not attest another target's handoff")
	}
	if _, err := control.PutEntity(EntityInput{ID: "entity-attestation", DisplayName: "Attestation"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpsertNode(NodeRecordInput{NodeID: identity.NodeID, EntityID: "entity-attestation", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: identity.PublicKey, TrustLevel: NodeTrustTrusted}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpsertNode(NodeRecordInput{NodeID: "source-computer", EntityID: "entity-attestation", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", PublicKey: newTestNodeKey(t).publicKey, TrustLevel: NodeTrustTrusted}); err != nil {
		t.Fatal(err)
	}
	enabled := true
	if _, err := control.UpsertEndpoint("source-computer", NodeEndpointInput{Capability: snapshotHandoffControlCapability, URL: "https://source.example/api/volumes", Enabled: &enabled}); err != nil {
		t.Fatal(err)
	}
	request, err := control.NewVolumeSnapshotHandoffAttestationRequest("source-computer", "volume-1", "snapshot-1", "handoff-1", attestation)
	if err != nil {
		t.Fatal(err)
	}
	if request.URL.String() != "https://source.example/api/volumes/volume-1/snapshots/snapshot-1/handoffs/handoff-1/attestations" || request.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("unexpected attestation request: %s %#v", request.URL.String(), request.Header)
	}
}

func TestTargetComputerSubmitsImportedHandoffAttestationToSource(t *testing.T) {
	sourceStore, sourceController, sourceVolume := snapshotTestVolume(t)
	if err := os.MkdirAll(sourceController.pocketVolumePath(sourceVolume.ID), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sourceController.pocketVolumePath(sourceVolume.ID), "state.txt"), []byte("cross-computer state"), 0o600); err != nil {
		t.Fatal(err)
	}
	sourceSnapshot, err := sourceController.CreateVolumeSnapshot(context.Background(), sourceVolume.ID)
	if err != nil {
		t.Fatal(err)
	}
	sourceControl := sourceStore.ControlPlane()
	if _, err := sourceControl.PutEntity(EntityInput{ID: "entity-cross-xsi", DisplayName: "Cross XSI"}); err != nil {
		t.Fatal(err)
	}
	sourceIdentity, _ := sourceStore.LocalIdentity()
	targetStore, targetController, targetVolume := snapshotTestVolume(t)
	targetControl := targetStore.ControlPlane()
	if _, err := targetControl.PutEntity(EntityInput{ID: "entity-cross-xsi", DisplayName: "Cross XSI"}); err != nil {
		t.Fatal(err)
	}
	targetIdentity, _ := targetStore.LocalIdentity()
	receiverPublic, receiverPrivate, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, node := range []NodeRecordInput{
		{NodeID: sourceIdentity.NodeID, EntityID: "entity-cross-xsi", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: sourceIdentity.PublicKey, RPCCertificate: sourceIdentity.RPCCertificate, TrustLevel: NodeTrustTrusted, LastSeen: now},
		{NodeID: targetIdentity.NodeID, EntityID: "entity-cross-xsi", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", PublicKey: targetIdentity.PublicKey, RPCCertificate: targetIdentity.RPCCertificate, TrustLevel: NodeTrustTrusted, LastSeen: now},
		{NodeID: "receiver-link", EntityID: "entity-cross-xsi", PeerRole: PeerRoleLink, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: base64.RawStdEncoding.EncodeToString(receiverPublic), TrustLevel: NodeTrustPaired, LastSeen: now},
	} {
		if _, err := sourceStore.UpsertNode(node); err != nil {
			t.Fatal(err)
		}
	}
	for _, node := range []NodeRecordInput{
		{NodeID: targetIdentity.NodeID, EntityID: "entity-cross-xsi", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: targetIdentity.PublicKey, RPCCertificate: targetIdentity.RPCCertificate, TrustLevel: NodeTrustTrusted, LastSeen: now},
		{NodeID: sourceIdentity.NodeID, EntityID: "entity-cross-xsi", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", PublicKey: sourceIdentity.PublicKey, RPCCertificate: sourceIdentity.RPCCertificate, TrustLevel: NodeTrustTrusted, LastSeen: now},
		{NodeID: "receiver-link", EntityID: "entity-cross-xsi", PeerRole: PeerRoleLink, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: base64.RawStdEncoding.EncodeToString(receiverPublic), TrustLevel: NodeTrustPaired, LastSeen: now},
	} {
		if _, err := targetStore.UpsertNode(node); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := sourceControl.UpsertEndpoint("receiver-link", NodeEndpointInput{Capability: snapshotHandoffReceiverCapability, URL: "http://127.0.0.1:9444/receive"}); err != nil {
		t.Fatal(err)
	}
	handoff, err := sourceController.RequestVolumeSnapshotHandoff(context.Background(), sourceVolume.ID, sourceSnapshot.ID, PocketVolumeSnapshotHandoffInput{TargetComputerNodeID: targetIdentity.NodeID, ReceiverNodeID: "receiver-link"})
	if err != nil {
		t.Fatal(err)
	}
	receipt := PocketVolumeSnapshotHandoffReceipt{ReceiverNodeID: "receiver-link", ReceivedAt: time.Now().UTC()}
	receipt.Signature = base64.RawStdEncoding.EncodeToString(ed25519.Sign(receiverPrivate, []byte(snapshotHandoffReceiptSigningPayload(sourceSnapshot, handoff, receipt.ReceivedAt))))
	handoff, err = sourceController.ConfirmVolumeSnapshotHandoff(context.Background(), sourceVolume.ID, sourceSnapshot.ID, handoff.ID, receipt)
	if err != nil {
		t.Fatal(err)
	}

	sourceArchive, err := os.ReadFile(sourceController.volumeSnapshotPath(sourceSnapshot.ID))
	if err != nil {
		t.Fatal(err)
	}
	targetArchive := targetController.volumeSnapshotPath(sourceSnapshot.ID)
	if err := os.MkdirAll(filepath.Dir(targetArchive), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(targetArchive, sourceArchive, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := targetController.ImportVolumeSnapshot(context.Background(), targetVolume.ID, PocketVolumeSnapshotImportInput{ID: sourceSnapshot.ID, VolumeManifestID: sourceSnapshot.ManifestID, SizeBytes: sourceSnapshot.SizeBytes, SHA256: sourceSnapshot.SHA256}); err != nil {
		t.Fatal(err)
	}
	sourceSupervisor := NewSupervisor(sourceController.root, HostDesktop, sourceStore, &fakeRunner{})
	sourceSupervisor.pocketController = sourceController
	sourceServer := NewServer(HostDesktop, NewCatalog(nil), sourceStore, sourceSupervisor)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	rpcServer, err := sourceServer.NewNodeControlRPCServer(listener)
	if err != nil {
		_ = listener.Close()
		t.Fatal(err)
	}
	serveDone := make(chan error, 1)
	go func() { serveDone <- rpcServer.Serve(context.Background()) }()
	defer func() {
		_ = rpcServer.Close()
		if serveErr := <-serveDone; serveErr != nil {
			t.Errorf("serve source snapshot handoff Node-control RPC: %v", serveErr)
		}
	}()
	address, ok := rpcServer.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatal("source snapshot handoff Node-control RPC did not expose a TCP address")
	}
	rpcURL, err := NodeControlAdvertiseURL("127.0.0.1", address.Port)
	if err != nil {
		t.Fatal(err)
	}
	enabled := true
	if _, err := targetControl.UpsertEndpoint(sourceIdentity.NodeID, NodeEndpointInput{Capability: nodeControlEndpointCapability, URL: rpcURL, Enabled: &enabled}); err != nil {
		t.Fatal(err)
	}
	result, err := targetControl.SubmitVolumeSnapshotHandoffAttestation(context.Background(), targetVolume.ID, PocketVolumeSnapshotHandoffSubmitInput{SourceComputerNodeID: sourceIdentity.NodeID, SourceSnapshot: sourceSnapshot, Handoff: handoff, Stage: PocketVolumeSnapshotHandoffImported})
	if err != nil || result.Status != PocketVolumeSnapshotHandoffImported || len(result.Attestations) != 1 {
		t.Fatalf("target import submission result=%+v err=%v", result, err)
	}
	if _, err := targetController.RestoreVolumeSnapshot(context.Background(), targetVolume.ID, sourceSnapshot.ID); err != nil {
		t.Fatal(err)
	}
	result, err = targetControl.SubmitVolumeSnapshotHandoffAttestation(context.Background(), targetVolume.ID, PocketVolumeSnapshotHandoffSubmitInput{SourceComputerNodeID: sourceIdentity.NodeID, SourceSnapshot: sourceSnapshot, Handoff: result, Stage: PocketVolumeSnapshotHandoffRestored})
	if err != nil || result.Status != PocketVolumeSnapshotHandoffRestored || len(result.Attestations) != 2 {
		t.Fatalf("target restore submission result=%+v err=%v", result, err)
	}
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
