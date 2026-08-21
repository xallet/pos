package runtime

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
)

// CreateVolumeSnapshot exports a stopped transferable-local volume to an
// Xallet-owned archive. It intentionally does not publish or transmit the
// artifact: moving it between Computers is a separately authorized transport
// operation.
func (c *PocketController) CreateVolumeSnapshot(ctx context.Context, volumeID string) (PocketVolumeSnapshot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	record, volumeIndex, volume, err := c.snapshotEligibleVolume(volumeID)
	if err != nil {
		return PocketVolumeSnapshot{}, err
	}
	if err := ctx.Err(); err != nil {
		return PocketVolumeSnapshot{}, err
	}
	path := c.pocketVolumePath(volume.ID)
	if volume.HostPath != "" {
		path = volume.HostPath
	}
	if err := c.localXSI.EnsureVolume(ctx, path, nil); err != nil {
		return PocketVolumeSnapshot{}, fmt.Errorf("prepare volume %s for snapshot: %w", volume.ID, err)
	}

	snapshot := PocketVolumeSnapshot{ID: uuid.NewString(), VolumeID: volume.ID, ManifestID: volume.ManifestID, CreatedAt: time.Now().UTC()}
	archivePath := c.volumeSnapshotPath(snapshot.ID)
	if err := os.MkdirAll(filepath.Dir(archivePath), 0o700); err != nil {
		return PocketVolumeSnapshot{}, err
	}
	temporary, err := os.CreateTemp(filepath.Dir(archivePath), ".snapshot-*.tar.gz")
	if err != nil {
		return PocketVolumeSnapshot{}, err
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if err := writeVolumeSnapshot(ctx, temporary, path); err != nil {
		_ = temporary.Close()
		return PocketVolumeSnapshot{}, err
	}
	if err := temporary.Close(); err != nil {
		return PocketVolumeSnapshot{}, err
	}
	snapshot.SizeBytes, snapshot.SHA256, err = snapshotFileDigest(temporaryPath)
	if err != nil {
		return PocketVolumeSnapshot{}, err
	}
	if err := os.Rename(temporaryPath, archivePath); err != nil {
		return PocketVolumeSnapshot{}, err
	}

	volume.Snapshots = append(volume.Snapshots, snapshot)
	record.Volumes[volumeIndex] = volume
	if _, err := c.store.SetPocketVolumes(record.ID, record.Volumes); err != nil {
		_ = os.Remove(archivePath)
		return PocketVolumeSnapshot{}, err
	}
	c.auditApplicationVolume("APPLICATION_VOLUME_SNAPSHOT_EXPORTED", volume, map[string]any{"snapshotId": snapshot.ID, "sizeBytes": snapshot.SizeBytes, "sha256": snapshot.SHA256})
	return snapshot, nil
}

// RestoreVolumeSnapshot restores a local XSI snapshot into an empty,
// stopped transferable-local volume. Requiring an empty destination prevents
// a restore from silently deleting current data. Importing a snapshot received
// from another Computer will use this same validation once peer transfer is
// implemented.
func (c *PocketController) RestoreVolumeSnapshot(ctx context.Context, volumeID, snapshotID string) (PocketVolumeSnapshot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	record, volumeIndex, volume, err := c.snapshotEligibleVolume(volumeID)
	if err != nil {
		return PocketVolumeSnapshot{}, err
	}
	var snapshot PocketVolumeSnapshot
	for _, candidate := range volume.Snapshots {
		if candidate.ID == snapshotID {
			snapshot = candidate
			break
		}
	}
	if snapshot.ID == "" || snapshot.VolumeID != volume.ID {
		return PocketVolumeSnapshot{}, ErrPocketVolumeSnapshotNotFound
	}
	if snapshot.ManifestID != volume.ManifestID {
		return PocketVolumeSnapshot{}, errors.New("volume snapshot belongs to a different logical volume")
	}
	archivePath := c.volumeSnapshotPath(snapshot.ID)
	size, digest, err := snapshotFileDigest(archivePath)
	if err != nil {
		if os.IsNotExist(err) {
			return PocketVolumeSnapshot{}, ErrPocketVolumeSnapshotNotFound
		}
		return PocketVolumeSnapshot{}, err
	}
	if size != snapshot.SizeBytes || digest != snapshot.SHA256 {
		return PocketVolumeSnapshot{}, errors.New("volume snapshot integrity check failed")
	}
	path := c.pocketVolumePath(volume.ID)
	if volume.HostPath != "" {
		path = volume.HostPath
	}
	if err := restoreVolumeSnapshot(ctx, archivePath, path); err != nil {
		return PocketVolumeSnapshot{}, err
	}
	restoredAt := time.Now().UTC()
	snapshot.RestoredAt = &restoredAt
	for index := range volume.Snapshots {
		if volume.Snapshots[index].ID == snapshot.ID {
			volume.Snapshots[index] = snapshot
			break
		}
	}
	volume.UpdatedAt = restoredAt
	record.Volumes[volumeIndex] = volume
	if _, err := c.store.SetPocketVolumes(record.ID, record.Volumes); err != nil {
		return PocketVolumeSnapshot{}, err
	}
	c.auditApplicationVolume("APPLICATION_VOLUME_SNAPSHOT_RESTORED", volume, map[string]any{"snapshotId": snapshot.ID, "sha256": snapshot.SHA256})
	return snapshot, nil
}

// ImportVolumeSnapshot admits a Link-staged archive into a stopped local XSI
// volume only after the target daemon independently verifies its exact digest
// and size. It deliberately does not accept an archive path or reader.
func (c *PocketController) ImportVolumeSnapshot(ctx context.Context, volumeID string, input PocketVolumeSnapshotImportInput) (PocketVolumeSnapshot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return PocketVolumeSnapshot{}, err
	}
	record, volumeIndex, volume, err := c.snapshotEligibleVolume(volumeID)
	if err != nil {
		return PocketVolumeSnapshot{}, err
	}
	if _, err := uuid.Parse(strings.TrimSpace(input.ID)); err != nil || input.SizeBytes <= 0 || len(input.SHA256) != sha256.Size*2 {
		return PocketVolumeSnapshot{}, errors.New("snapshot import metadata is invalid")
	}
	manifestID := strings.TrimSpace(input.VolumeManifestID)
	if manifestID == "" {
		return PocketVolumeSnapshot{}, errors.New("snapshot import requires the source volume manifest id")
	}
	if manifestID != volume.ManifestID {
		return PocketVolumeSnapshot{}, errors.New("snapshot import belongs to a different logical volume")
	}
	if _, err := hex.DecodeString(input.SHA256); err != nil {
		return PocketVolumeSnapshot{}, errors.New("snapshot import digest is invalid")
	}
	for _, existing := range volume.Snapshots {
		if existing.ID != input.ID {
			continue
		}
		if existing.SizeBytes == input.SizeBytes && existing.ManifestID == manifestID && existing.SHA256 == strings.ToLower(input.SHA256) {
			return existing, nil
		}
		return PocketVolumeSnapshot{}, errors.New("snapshot id already belongs to a different archive")
	}
	snapshot := PocketVolumeSnapshot{ID: input.ID, VolumeID: volume.ID, ManifestID: manifestID, SizeBytes: input.SizeBytes, SHA256: strings.ToLower(input.SHA256), CreatedAt: time.Now().UTC()}
	if err := c.verifyVolumeSnapshotArtifact(snapshot); err != nil {
		return PocketVolumeSnapshot{}, err
	}
	volume.Snapshots = append(volume.Snapshots, snapshot)
	record.Volumes[volumeIndex] = volume
	if _, err := c.store.SetPocketVolumes(record.ID, record.Volumes); err != nil {
		return PocketVolumeSnapshot{}, err
	}
	c.auditApplicationVolume("APPLICATION_VOLUME_SNAPSHOT_IMPORTED", volume, map[string]any{"snapshotId": snapshot.ID, "sizeBytes": snapshot.SizeBytes, "sha256": snapshot.SHA256})
	return snapshot, nil
}

func (c *PocketController) VolumeSnapshots(volumeID string) ([]PocketVolumeSnapshot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	volume, err := c.store.GetPocketVolume(volumeID)
	if err != nil {
		return nil, err
	}
	expired := map[string][]string{}
	now := time.Now().UTC()
	for index := range volume.Snapshots {
		if handoffIDs := expireSnapshotHandoffs(&volume.Snapshots[index], now); len(handoffIDs) > 0 {
			expired[volume.Snapshots[index].ID] = handoffIDs
		}
	}
	if len(expired) > 0 {
		record, err := c.store.GetPocketRuntime(volume.ApplicationID)
		if err != nil {
			return nil, err
		}
		for index := range record.Volumes {
			if record.Volumes[index].ID == volume.ID {
				record.Volumes[index].Snapshots = volume.Snapshots
				if _, err := c.store.SetPocketVolumes(record.ID, record.Volumes); err != nil {
					return nil, err
				}
				for snapshotID, handoffIDs := range expired {
					c.auditExpiredSnapshotHandoffs(record.Volumes[index], snapshotID, handoffIDs)
				}
				break
			}
		}
	}
	return append([]PocketVolumeSnapshot(nil), volume.Snapshots...), nil
}

const (
	snapshotHandoffReceiverCapability = "nearby.file.receive"
	snapshotHandoffControlCapability  = "xsi.snapshot.handoff.control"
	snapshotHandoffLifetime           = 10 * time.Minute
)

type PocketVolumeSnapshotHandoffInput struct {
	TargetComputerNodeID string `json:"targetComputerNodeId"`
	ReceiverNodeID       string `json:"receiverNodeId,omitempty"`
}

// PocketVolumeSnapshotHandoffReceipt is signed by the receiver Link peer
// after it has verified the source handoff and written the archive to its own
// private Nearby inbox. It contains no file name, local path, credentials, or
// archive bytes.
type PocketVolumeSnapshotHandoffReceipt struct {
	ReceiverNodeID string    `json:"receiverNodeId"`
	ReceivedAt     time.Time `json:"receivedAt"`
	Signature      string    `json:"signature"`
}

// PocketVolumeSnapshotHandoffAttestationInput is signed by the selected
// target Computer after its local provider has imported or restored the
// verified archive. It carries no local artifact reference, path, or bytes.
type PocketVolumeSnapshotHandoffAttestationInput struct {
	Stage          PocketVolumeSnapshotHandoffStatus `json:"stage"`
	ComputerNodeID string                            `json:"computerNodeId"`
	TargetVolumeID string                            `json:"targetVolumeId"`
	OccurredAt     time.Time                         `json:"occurredAt"`
	Signature      string                            `json:"signature"`
}

// PocketVolumeSnapshotImportInput describes an archive a local Link provider
// already staged at the target Computer's fixed Xallet snapshot location.
// Archive bytes and source paths never cross this API boundary.
type PocketVolumeSnapshotImportInput struct {
	ID               string `json:"id"`
	VolumeManifestID string `json:"volumeManifestId,omitempty"`
	SizeBytes        int64  `json:"sizeBytes"`
	SHA256           string `json:"sha256"`
}

// PocketVolumeSnapshotHandoffSubmitInput is supplied to the target Computer
// after its local import or restore. The source snapshot and handoff are
// signed control metadata obtained through the normal peer path, never bytes.
type PocketVolumeSnapshotHandoffSubmitInput struct {
	SourceComputerNodeID string                            `json:"sourceComputerNodeId"`
	SourceSnapshot       PocketVolumeSnapshot              `json:"sourceSnapshot"`
	Handoff              PocketVolumeSnapshotHandoff       `json:"handoff"`
	Stage                PocketVolumeSnapshotHandoffStatus `json:"stage"`
}

// SignVolumeSnapshotHandoffAttestation creates the target Computer signature
// consumed by the source handoff record. A target-local storage provider calls
// this only after it has completed and verified its private import or restore.
func (c *ControlPlane) SignVolumeSnapshotHandoffAttestation(snapshot PocketVolumeSnapshot, handoff PocketVolumeSnapshotHandoff, targetVolumeID string, stage PocketVolumeSnapshotHandoffStatus, occurredAt time.Time) (PocketVolumeSnapshotHandoffAttestationInput, error) {
	if stage != PocketVolumeSnapshotHandoffImported && stage != PocketVolumeSnapshotHandoffRestored {
		return PocketVolumeSnapshotHandoffAttestationInput{}, errors.New("snapshot hand-off attestation stage must be imported or restored")
	}
	identity, err := c.store.localIdentityForSigning()
	if err != nil {
		return PocketVolumeSnapshotHandoffAttestationInput{}, err
	}
	if identity.NodeID != handoff.TargetComputerNodeID {
		return PocketVolumeSnapshotHandoffAttestationInput{}, errors.New("local Computer is not the snapshot hand-off target")
	}
	if strings.TrimSpace(targetVolumeID) == "" {
		return PocketVolumeSnapshotHandoffAttestationInput{}, errors.New("target volume id is required for snapshot hand-off attestation")
	}
	privateKey, err := base64.RawStdEncoding.DecodeString(identity.PrivateKey)
	if err != nil || len(privateKey) != ed25519.PrivateKeySize {
		return PocketVolumeSnapshotHandoffAttestationInput{}, errors.New("local Computer has no valid signing key")
	}
	if occurredAt.IsZero() {
		occurredAt = c.now()
	}
	attestation := PocketVolumeSnapshotHandoffAttestationInput{Stage: stage, ComputerNodeID: identity.NodeID, TargetVolumeID: strings.TrimSpace(targetVolumeID), OccurredAt: occurredAt.UTC()}
	attestation.Signature = base64.RawStdEncoding.EncodeToString(ed25519.Sign(ed25519.PrivateKey(privateKey), []byte(snapshotHandoffAttestationSigningPayload(snapshot, handoff, attestation))))
	return attestation, nil
}

// NewVolumeSnapshotHandoffAttestationRequest targets the source Computer's
// advertised XSI handoff endpoint. The body itself is signed by the target
// Computer, so this is not an operator-control request and needs no admin
// token or copied session credential.
func (c *ControlPlane) NewVolumeSnapshotHandoffAttestationRequest(sourceNodeID, volumeID, snapshotID, handoffID string, attestation PocketVolumeSnapshotHandoffAttestationInput) (*http.Request, error) {
	entity, err := c.GetEntity()
	if err != nil {
		return nil, err
	}
	source, found := c.store.GetNode(strings.TrimSpace(sourceNodeID))
	if !found || source.EntityID != entity.ID || !isMainPeer(source) || (source.TrustLevel != NodeTrustPaired && source.TrustLevel != NodeTrustTrusted) {
		return nil, errors.New("snapshot hand-off source is not a trusted Main peer")
	}
	endpoints, err := c.ListEndpoints(source.NodeID)
	if err != nil {
		return nil, err
	}
	endpoint := NodeEndpoint{}
	for _, candidate := range endpoints {
		if candidate.Capability == snapshotHandoffControlCapability && candidate.Enabled {
			endpoint = candidate
			break
		}
	}
	if endpoint.URL == "" {
		return nil, errors.New("snapshot hand-off source has no enabled XSI handoff endpoint")
	}
	target, err := url.Parse(endpoint.URL)
	if err != nil || target.Scheme == "" || target.Host == "" {
		return nil, errors.New("snapshot hand-off source endpoint URL is invalid")
	}
	target.Path = strings.TrimRight(target.Path, "/") + "/" + url.PathEscape(volumeID) + "/snapshots/" + url.PathEscape(snapshotID) + "/handoffs/" + url.PathEscape(handoffID) + "/attestations"
	target.RawPath = ""
	payload, err := json.Marshal(attestation)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequest(http.MethodPost, target.String(), bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	return request, nil
}

// SubmitVolumeSnapshotHandoffAttestation verifies the source handoff against
// the target's local imported/restored archive, signs the stage with the
// target Computer key, and posts it back to the source Computer. The target
// never sends an archive, local path, or private inbox reference.
func (c *ControlPlane) SubmitVolumeSnapshotHandoffAttestation(ctx context.Context, targetVolumeID string, input PocketVolumeSnapshotHandoffSubmitInput) (PocketVolumeSnapshotHandoff, error) {
	if err := ctx.Err(); err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	if input.Stage != PocketVolumeSnapshotHandoffImported && input.Stage != PocketVolumeSnapshotHandoffRestored {
		return PocketVolumeSnapshotHandoff{}, errors.New("snapshot hand-off submission stage must be imported or restored")
	}
	targetVolumeID = strings.TrimSpace(targetVolumeID)
	if targetVolumeID == "" {
		return PocketVolumeSnapshotHandoff{}, errors.New("target volume id is required for snapshot hand-off submission")
	}
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	if input.Handoff.SourceComputerNodeID != strings.TrimSpace(input.SourceComputerNodeID) || input.Handoff.TargetComputerNodeID != identity.NodeID || input.Handoff.SnapshotID != input.SourceSnapshot.ID {
		return PocketVolumeSnapshotHandoff{}, errors.New("snapshot hand-off submission does not match this target Computer")
	}
	entity, err := c.GetEntity()
	if err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	source, found := c.store.GetNode(input.SourceComputerNodeID)
	if !found || source.EntityID != entity.ID || !isMainPeer(source) || (source.TrustLevel != NodeTrustPaired && source.TrustLevel != NodeTrustTrusted) {
		return PocketVolumeSnapshotHandoff{}, errors.New("snapshot hand-off source is not a trusted Main peer")
	}
	if err := verifySnapshotHandoffSource(source, input.SourceSnapshot, input.Handoff); err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	if input.Handoff.Status != PocketVolumeSnapshotHandoffReceived && input.Handoff.Status != PocketVolumeSnapshotHandoffImported {
		return PocketVolumeSnapshotHandoff{}, fmt.Errorf("snapshot hand-off source state is %s", input.Handoff.Status)
	}
	if input.Stage == PocketVolumeSnapshotHandoffImported && input.Handoff.Status != PocketVolumeSnapshotHandoffReceived {
		return PocketVolumeSnapshotHandoff{}, errors.New("snapshot hand-off must be received before import attestation")
	}
	if input.Stage == PocketVolumeSnapshotHandoffRestored && input.Handoff.Status != PocketVolumeSnapshotHandoffImported {
		return PocketVolumeSnapshotHandoff{}, errors.New("snapshot hand-off must be imported before restore attestation")
	}
	volume, err := c.store.GetPocketVolume(targetVolumeID)
	if err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	if input.SourceSnapshot.ManifestID == "" || input.SourceSnapshot.ManifestID != volume.ManifestID {
		return PocketVolumeSnapshotHandoff{}, errors.New("source snapshot does not match the target logical volume")
	}
	var localSnapshot PocketVolumeSnapshot
	for _, candidate := range volume.Snapshots {
		if candidate.ID == input.SourceSnapshot.ID {
			localSnapshot = candidate
			break
		}
	}
	if localSnapshot.ID == "" || localSnapshot.SizeBytes != input.SourceSnapshot.SizeBytes || !strings.EqualFold(localSnapshot.SHA256, input.SourceSnapshot.SHA256) || localSnapshot.ManifestID != input.SourceSnapshot.ManifestID {
		return PocketVolumeSnapshotHandoff{}, errors.New("target Computer has not imported the verified source snapshot")
	}
	if input.Stage == PocketVolumeSnapshotHandoffRestored && localSnapshot.RestoredAt == nil {
		return PocketVolumeSnapshotHandoff{}, errors.New("target Computer has not restored the source snapshot")
	}
	attestation, err := c.SignVolumeSnapshotHandoffAttestation(input.SourceSnapshot, input.Handoff, targetVolumeID, input.Stage, c.now())
	if err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	request, err := c.NewVolumeSnapshotHandoffAttestationRequest(input.SourceComputerNodeID, input.SourceSnapshot.VolumeID, input.SourceSnapshot.ID, input.Handoff.ID, attestation)
	if err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	response, err := c.client.Do(request)
	if err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 8<<10))
		return PocketVolumeSnapshotHandoff{}, fmt.Errorf("source snapshot hand-off attestation rejected: %s", strings.TrimSpace(string(body)))
	}
	var result PocketVolumeSnapshotHandoff
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	return result, nil
}

// RequestVolumeSnapshotHandoff creates the control-plane half of a peer
// snapshot transfer. It proves which trusted Computer should receive the
// archive and which enabled Nearby endpoint may handle it, but intentionally
// leaves stream negotiation and bytes to that endpoint's link client.
func (c *PocketController) RequestVolumeSnapshotHandoff(ctx context.Context, volumeID, snapshotID string, input PocketVolumeSnapshotHandoffInput) (PocketVolumeSnapshotHandoff, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	record, volumeIndex, volume, err := c.snapshotEligibleVolume(volumeID)
	if err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	snapshotIndex, snapshot, ok := pocketVolumeSnapshotByID(volume, snapshotID)
	if !ok {
		return PocketVolumeSnapshotHandoff{}, ErrPocketVolumeSnapshotNotFound
	}
	if err := c.verifyVolumeSnapshotArtifact(snapshot); err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	if expired := expireSnapshotHandoffs(&snapshot, time.Now().UTC()); len(expired) > 0 {
		volume.Snapshots[snapshotIndex] = snapshot
		record.Volumes[volumeIndex] = volume
		if _, err := c.store.SetPocketVolumes(record.ID, record.Volumes); err != nil {
			return PocketVolumeSnapshotHandoff{}, err
		}
		c.auditExpiredSnapshotHandoffs(volume, snapshot.ID, expired)
	}
	control := c.store.ControlPlane()
	if control == nil {
		return PocketVolumeSnapshotHandoff{}, errors.New("snapshot hand-off control plane is unavailable")
	}
	entity, err := control.GetEntity()
	if err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	identity, err := c.store.localIdentityForSigning()
	if err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	targetID := strings.TrimSpace(input.TargetComputerNodeID)
	receiverID := strings.TrimSpace(input.ReceiverNodeID)
	if targetID == "" {
		return PocketVolumeSnapshotHandoff{}, errors.New("targetComputerNodeId is required")
	}
	if receiverID == "" {
		receiverID = targetID
	}
	target, ok := c.store.GetNode(targetID)
	if !ok {
		return PocketVolumeSnapshotHandoff{}, ErrNodeNotFound
	}
	if err := validateSnapshotHandoffNode(target, entity.ID, true); err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	receiver, ok := c.store.GetNode(receiverID)
	if !ok {
		return PocketVolumeSnapshotHandoff{}, ErrNodeNotFound
	}
	if err := validateSnapshotHandoffNode(receiver, entity.ID, false); err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	endpoints, err := control.ListEndpoints(receiverID)
	if err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	if !snapshotHandoffReceiverAvailable(endpoints) {
		return PocketVolumeSnapshotHandoff{}, fmt.Errorf("receiver node %s has no enabled %s endpoint", receiverID, snapshotHandoffReceiverCapability)
	}
	privateKey, err := base64.RawStdEncoding.DecodeString(identity.PrivateKey)
	if err != nil || len(privateKey) != ed25519.PrivateKeySize {
		return PocketVolumeSnapshotHandoff{}, errors.New("local node has no valid signing key")
	}
	now := time.Now().UTC()
	handoff := PocketVolumeSnapshotHandoff{
		ID:                   uuid.NewString(),
		SnapshotID:           snapshot.ID,
		SourceComputerNodeID: identity.NodeID,
		TargetComputerNodeID: target.NodeID,
		ReceiverNodeID:       receiver.NodeID,
		ReceiverCapability:   snapshotHandoffReceiverCapability,
		Status:               PocketVolumeSnapshotHandoffRequested,
		ExpiresAt:            now.Add(snapshotHandoffLifetime),
		CreatedAt:            now,
		UpdatedAt:            now,
	}
	handoff.Signature = base64.RawStdEncoding.EncodeToString(ed25519.Sign(ed25519.PrivateKey(privateKey), []byte(snapshotHandoffSigningPayload(snapshot, handoff))))
	snapshot.Handoffs = append(snapshot.Handoffs, handoff)
	volume.Snapshots[snapshotIndex] = snapshot
	record.Volumes[volumeIndex] = volume
	if _, err := c.store.SetPocketVolumes(record.ID, record.Volumes); err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	c.auditApplicationVolume("APPLICATION_VOLUME_SNAPSHOT_HANDOFF_REQUESTED", volume, map[string]any{"snapshotId": snapshot.ID, "handoffId": handoff.ID, "targetComputerNodeId": handoff.TargetComputerNodeID, "receiverNodeId": handoff.ReceiverNodeID, "expiresAt": handoff.ExpiresAt})
	return handoff, nil
}

func (c *PocketController) VolumeSnapshotHandoffs(volumeID, snapshotID string) ([]PocketVolumeSnapshotHandoff, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	volume, err := c.store.GetPocketVolume(volumeID)
	if err != nil {
		return nil, err
	}
	snapshotIndex, snapshot, ok := pocketVolumeSnapshotByID(volume, snapshotID)
	if !ok {
		return nil, ErrPocketVolumeSnapshotNotFound
	}
	if expired := expireSnapshotHandoffs(&snapshot, time.Now().UTC()); len(expired) > 0 {
		record, err := c.store.GetPocketRuntime(volume.ApplicationID)
		if err != nil {
			return nil, err
		}
		for index := range record.Volumes {
			if record.Volumes[index].ID == volume.ID {
				record.Volumes[index].Snapshots[snapshotIndex] = snapshot
				if _, err := c.store.SetPocketVolumes(record.ID, record.Volumes); err != nil {
					return nil, err
				}
				c.auditExpiredSnapshotHandoffs(record.Volumes[index], snapshot.ID, expired)
				break
			}
		}
	}
	return append([]PocketVolumeSnapshotHandoff(nil), snapshot.Handoffs...), nil
}

// ConfirmVolumeSnapshotHandoff records a receiver-signed Nearby receipt. The
// target host still needs an explicit import and restore workflow afterwards;
// this acknowledgment only proves the approved Link peer received the exact
// signed snapshot handoff while it was valid.
func (c *PocketController) ConfirmVolumeSnapshotHandoff(ctx context.Context, volumeID, snapshotID, handoffID string, receipt PocketVolumeSnapshotHandoffReceipt) (PocketVolumeSnapshotHandoff, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	record, volumeIndex, volume, err := c.snapshotEligibleVolume(volumeID)
	if err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	snapshotIndex, snapshot, found := pocketVolumeSnapshotByID(volume, snapshotID)
	if !found {
		return PocketVolumeSnapshotHandoff{}, ErrPocketVolumeSnapshotNotFound
	}
	handoffIndex := -1
	for index, candidate := range snapshot.Handoffs {
		if candidate.ID == handoffID {
			handoffIndex = index
			break
		}
	}
	if handoffIndex < 0 {
		return PocketVolumeSnapshotHandoff{}, ErrPocketVolumeSnapshotNotFound
	}
	handoff := snapshot.Handoffs[handoffIndex]
	now := time.Now().UTC()
	if handoff.Status == PocketVolumeSnapshotHandoffRequested && !handoff.ExpiresAt.After(now) {
		handoff.Status = PocketVolumeSnapshotHandoffExpired
		handoff.UpdatedAt = now
		snapshot.Handoffs[handoffIndex] = handoff
		volume.Snapshots[snapshotIndex] = snapshot
		record.Volumes[volumeIndex] = volume
		if _, err := c.store.SetPocketVolumes(record.ID, record.Volumes); err != nil {
			return PocketVolumeSnapshotHandoff{}, err
		}
		c.auditExpiredSnapshotHandoffs(volume, snapshot.ID, []string{handoff.ID})
		return handoff, nil
	}
	if handoff.Status == PocketVolumeSnapshotHandoffReceived {
		if handoff.ReceiverNodeID == receipt.ReceiverNodeID && handoff.ReceiptSignature == receipt.Signature && handoff.ReceivedAt != nil && handoff.ReceivedAt.Equal(receipt.ReceivedAt) {
			return handoff, nil
		}
		return PocketVolumeSnapshotHandoff{}, errors.New("snapshot hand-off already has a different receiver receipt")
	}
	if handoff.Status != PocketVolumeSnapshotHandoffRequested {
		return PocketVolumeSnapshotHandoff{}, fmt.Errorf("snapshot hand-off is %s", handoff.Status)
	}
	if receipt.ReceiverNodeID == "" || receipt.ReceiverNodeID != handoff.ReceiverNodeID || receipt.Signature == "" || receipt.ReceivedAt.IsZero() {
		return PocketVolumeSnapshotHandoff{}, errors.New("receiver receipt does not match the snapshot hand-off")
	}
	if receipt.ReceivedAt.Before(handoff.CreatedAt) || receipt.ReceivedAt.After(now.Add(time.Minute)) {
		return PocketVolumeSnapshotHandoff{}, errors.New("receiver receipt time is outside the permitted hand-off window")
	}
	control := c.store.ControlPlane()
	if control == nil {
		return PocketVolumeSnapshotHandoff{}, errors.New("snapshot hand-off control plane is unavailable")
	}
	entity, err := control.GetEntity()
	if err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	receiver, ok := c.store.GetNode(receipt.ReceiverNodeID)
	if !ok {
		return PocketVolumeSnapshotHandoff{}, ErrNodeNotFound
	}
	if err := validateSnapshotHandoffNode(receiver, entity.ID, false); err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	if err := verifySnapshotHandoffReceipt(receiver, snapshot, handoff, receipt); err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	receivedAt := receipt.ReceivedAt.UTC()
	handoff.Status = PocketVolumeSnapshotHandoffReceived
	handoff.ReceivedAt = &receivedAt
	handoff.ReceiptSignature = receipt.Signature
	handoff.UpdatedAt = now
	snapshot.Handoffs[handoffIndex] = handoff
	volume.Snapshots[snapshotIndex] = snapshot
	record.Volumes[volumeIndex] = volume
	if _, err := c.store.SetPocketVolumes(record.ID, record.Volumes); err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	c.auditApplicationVolume("APPLICATION_VOLUME_SNAPSHOT_HANDOFF_RECEIVED", volume, map[string]any{"snapshotId": snapshot.ID, "handoffId": handoff.ID, "targetComputerNodeId": handoff.TargetComputerNodeID, "receiverNodeId": handoff.ReceiverNodeID, "receivedAt": receivedAt})
	return handoff, nil
}

// AttestVolumeSnapshotHandoff records a target Computer's signed result for
// an external import or restore. It never receives a file path, archive byte,
// temporary transport credential, or provider-private artifact reference.
func (c *PocketController) AttestVolumeSnapshotHandoff(ctx context.Context, volumeID, snapshotID, handoffID string, input PocketVolumeSnapshotHandoffAttestationInput) (PocketVolumeSnapshotHandoff, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	record, volumeIndex, volume, err := c.snapshotEligibleVolume(volumeID)
	if err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	snapshotIndex, snapshot, found := pocketVolumeSnapshotByID(volume, snapshotID)
	if !found {
		return PocketVolumeSnapshotHandoff{}, ErrPocketVolumeSnapshotNotFound
	}
	handoffIndex := -1
	for index, candidate := range snapshot.Handoffs {
		if candidate.ID == handoffID {
			handoffIndex = index
			break
		}
	}
	if handoffIndex < 0 {
		return PocketVolumeSnapshotHandoff{}, ErrPocketVolumeSnapshotNotFound
	}
	handoff := snapshot.Handoffs[handoffIndex]
	if input.Stage != PocketVolumeSnapshotHandoffImported && input.Stage != PocketVolumeSnapshotHandoffRestored {
		return PocketVolumeSnapshotHandoff{}, errors.New("snapshot hand-off attestation stage must be imported or restored")
	}
	if input.ComputerNodeID == "" || input.ComputerNodeID != handoff.TargetComputerNodeID || strings.TrimSpace(input.TargetVolumeID) == "" || input.OccurredAt.IsZero() || input.Signature == "" {
		return PocketVolumeSnapshotHandoff{}, errors.New("snapshot hand-off attestation does not match the target Computer")
	}
	if snapshot.ManifestID != volume.ManifestID {
		return PocketVolumeSnapshotHandoff{}, errors.New("snapshot hand-off attestation does not match the source logical volume")
	}
	now := time.Now().UTC()
	if input.OccurredAt.After(now.Add(time.Minute)) || (handoff.ReceivedAt != nil && input.OccurredAt.Before(*handoff.ReceivedAt)) {
		return PocketVolumeSnapshotHandoff{}, errors.New("snapshot hand-off attestation time is outside the permitted window")
	}
	for _, existing := range handoff.Attestations {
		if existing.Stage != input.Stage {
			continue
		}
		if existing.ComputerNodeID == input.ComputerNodeID && existing.TargetVolumeID == input.TargetVolumeID && existing.OccurredAt.Equal(input.OccurredAt) && existing.Signature == input.Signature {
			return handoff, nil
		}
		return PocketVolumeSnapshotHandoff{}, errors.New("snapshot hand-off already has a different target attestation")
	}
	if (input.Stage == PocketVolumeSnapshotHandoffImported && handoff.Status != PocketVolumeSnapshotHandoffReceived) || (input.Stage == PocketVolumeSnapshotHandoffRestored && handoff.Status != PocketVolumeSnapshotHandoffImported) {
		return PocketVolumeSnapshotHandoff{}, fmt.Errorf("snapshot hand-off cannot attest %s while it is %s", input.Stage, handoff.Status)
	}
	control := c.store.ControlPlane()
	if control == nil {
		return PocketVolumeSnapshotHandoff{}, errors.New("snapshot hand-off control plane is unavailable")
	}
	entity, err := control.GetEntity()
	if err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	target, ok := c.store.GetNode(input.ComputerNodeID)
	if !ok {
		return PocketVolumeSnapshotHandoff{}, ErrNodeNotFound
	}
	if err := validateSnapshotHandoffNode(target, entity.ID, true); err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	if err := verifySnapshotHandoffAttestation(target, snapshot, handoff, input); err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	input.OccurredAt = input.OccurredAt.UTC()
	handoff.Status = input.Stage
	handoff.Attestations = append(handoff.Attestations, PocketVolumeSnapshotHandoffAttestation(input))
	handoff.UpdatedAt = now
	snapshot.Handoffs[handoffIndex] = handoff
	volume.Snapshots[snapshotIndex] = snapshot
	record.Volumes[volumeIndex] = volume
	if _, err := c.store.SetPocketVolumes(record.ID, record.Volumes); err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	c.auditApplicationVolume("APPLICATION_VOLUME_SNAPSHOT_HANDOFF_"+strings.ToUpper(string(input.Stage)), volume, map[string]any{"snapshotId": snapshot.ID, "handoffId": handoff.ID, "targetComputerNodeId": handoff.TargetComputerNodeID, "occurredAt": input.OccurredAt})
	return handoff, nil
}

func (c *PocketController) CancelVolumeSnapshotHandoff(ctx context.Context, volumeID, snapshotID, handoffID string) (PocketVolumeSnapshotHandoff, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	volume, err := c.store.GetPocketVolume(volumeID)
	if err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	record, err := c.store.GetPocketRuntime(volume.ApplicationID)
	if err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	volumeIndex, snapshotIndex, handoffIndex := -1, -1, -1
	for index, candidate := range record.Volumes {
		if candidate.ID != volume.ID {
			continue
		}
		volumeIndex = index
		for snapshotPosition, snapshot := range candidate.Snapshots {
			if snapshot.ID != snapshotID {
				continue
			}
			snapshotIndex = snapshotPosition
			for handoffPosition, handoff := range snapshot.Handoffs {
				if handoff.ID == handoffID {
					handoffIndex = handoffPosition
				}
			}
		}
	}
	if volumeIndex < 0 || snapshotIndex < 0 || handoffIndex < 0 {
		return PocketVolumeSnapshotHandoff{}, ErrPocketVolumeSnapshotNotFound
	}
	handoff := record.Volumes[volumeIndex].Snapshots[snapshotIndex].Handoffs[handoffIndex]
	if handoff.Status == PocketVolumeSnapshotHandoffRequested && !handoff.ExpiresAt.After(time.Now().UTC()) {
		handoff.Status = PocketVolumeSnapshotHandoffExpired
		handoff.UpdatedAt = time.Now().UTC()
		record.Volumes[volumeIndex].Snapshots[snapshotIndex].Handoffs[handoffIndex] = handoff
		if _, err := c.store.SetPocketVolumes(record.ID, record.Volumes); err != nil {
			return PocketVolumeSnapshotHandoff{}, err
		}
		c.auditExpiredSnapshotHandoffs(record.Volumes[volumeIndex], snapshotID, []string{handoff.ID})
		return handoff, nil
	}
	if handoff.Status == PocketVolumeSnapshotHandoffCancelled {
		return handoff, nil
	}
	if handoff.Status == PocketVolumeSnapshotHandoffReceived || handoff.Status == PocketVolumeSnapshotHandoffImported || handoff.Status == PocketVolumeSnapshotHandoffRestored {
		return PocketVolumeSnapshotHandoff{}, errors.New("received snapshot hand-off cannot be cancelled")
	}
	handoff.Status = PocketVolumeSnapshotHandoffCancelled
	handoff.UpdatedAt = time.Now().UTC()
	record.Volumes[volumeIndex].Snapshots[snapshotIndex].Handoffs[handoffIndex] = handoff
	if _, err := c.store.SetPocketVolumes(record.ID, record.Volumes); err != nil {
		return PocketVolumeSnapshotHandoff{}, err
	}
	c.auditApplicationVolume("APPLICATION_VOLUME_SNAPSHOT_HANDOFF_CANCELLED", record.Volumes[volumeIndex], map[string]any{"snapshotId": snapshotID, "handoffId": handoff.ID, "targetComputerNodeId": handoff.TargetComputerNodeID})
	return handoff, nil
}

func pocketVolumeSnapshotByID(volume PocketVolumeRecord, snapshotID string) (int, PocketVolumeSnapshot, bool) {
	for index, snapshot := range volume.Snapshots {
		if snapshot.ID == snapshotID {
			return index, snapshot, true
		}
	}
	return -1, PocketVolumeSnapshot{}, false
}

func (c *PocketController) verifyVolumeSnapshotArtifact(snapshot PocketVolumeSnapshot) error {
	size, digest, err := snapshotFileDigest(c.volumeSnapshotPath(snapshot.ID))
	if err != nil {
		if os.IsNotExist(err) {
			return ErrPocketVolumeSnapshotNotFound
		}
		return err
	}
	if size != snapshot.SizeBytes || digest != snapshot.SHA256 {
		return errors.New("volume snapshot integrity check failed")
	}
	return nil
}

func (c *PocketController) auditExpiredSnapshotHandoffs(volume PocketVolumeRecord, snapshotID string, handoffIDs []string) {
	for _, handoffID := range handoffIDs {
		c.auditApplicationVolume("APPLICATION_VOLUME_SNAPSHOT_HANDOFF_EXPIRED", volume, map[string]any{"snapshotId": snapshotID, "handoffId": handoffID})
	}
}

func expireSnapshotHandoffs(snapshot *PocketVolumeSnapshot, now time.Time) []string {
	expired := []string{}
	for index := range snapshot.Handoffs {
		handoff := &snapshot.Handoffs[index]
		if handoff.Status == PocketVolumeSnapshotHandoffRequested && !handoff.ExpiresAt.After(now) {
			handoff.Status = PocketVolumeSnapshotHandoffExpired
			handoff.UpdatedAt = now
			expired = append(expired, handoff.ID)
		}
	}
	return expired
}

func validateSnapshotHandoffNode(node NodeRecord, entityID string, requireHost bool) error {
	if node.EntityID != entityID || (node.TrustLevel != NodeTrustPaired && node.TrustLevel != NodeTrustTrusted) {
		return ErrNodeNotTrusted
	}
	if requireHost && !isRuntimePeer(node) {
		return errors.New("snapshot hand-off target must be a host Computer")
	}
	return nil
}

func snapshotHandoffReceiverAvailable(endpoints []NodeEndpoint) bool {
	for _, endpoint := range endpoints {
		if endpoint.Capability == snapshotHandoffReceiverCapability && endpoint.Enabled && strings.TrimSpace(endpoint.URL) != "" {
			return true
		}
	}
	return false
}

func snapshotHandoffSigningPayload(snapshot PocketVolumeSnapshot, handoff PocketVolumeSnapshotHandoff) string {
	return strings.Join([]string{
		handoff.ID, handoff.SnapshotID, snapshot.VolumeID, snapshot.ManifestID, snapshot.SHA256, fmt.Sprintf("%d", snapshot.SizeBytes),
		handoff.SourceComputerNodeID, handoff.TargetComputerNodeID, handoff.ReceiverNodeID,
		handoff.ReceiverCapability, string(handoff.Status), handoff.ExpiresAt.UTC().Format(time.RFC3339Nano),
	}, "\x00")
}

func snapshotHandoffReceiptSigningPayload(snapshot PocketVolumeSnapshot, handoff PocketVolumeSnapshotHandoff, receivedAt time.Time) string {
	return strings.Join([]string{
		"xallet-snapshot-handoff-receipt-v1", handoff.ID, handoff.Signature,
		snapshot.ID, snapshot.VolumeID, snapshot.ManifestID, snapshot.SHA256, fmt.Sprintf("%d", snapshot.SizeBytes),
		handoff.SourceComputerNodeID, handoff.TargetComputerNodeID, handoff.ReceiverNodeID,
		receivedAt.UTC().Format(time.RFC3339Nano),
	}, "\x00")
}

func snapshotHandoffAttestationSigningPayload(snapshot PocketVolumeSnapshot, handoff PocketVolumeSnapshotHandoff, attestation PocketVolumeSnapshotHandoffAttestationInput) string {
	return strings.Join([]string{
		"xallet-snapshot-handoff-attestation-v1", handoff.ID, handoff.Signature,
		snapshot.ID, snapshot.VolumeID, snapshot.ManifestID, snapshot.SHA256, fmt.Sprintf("%d", snapshot.SizeBytes),
		handoff.SourceComputerNodeID, handoff.TargetComputerNodeID, handoff.ReceiverNodeID,
		handoff.ReceiptSignature, string(attestation.Stage), attestation.ComputerNodeID, attestation.TargetVolumeID,
		attestation.OccurredAt.UTC().Format(time.RFC3339Nano),
	}, "\x00")
}

func verifySnapshotHandoffReceipt(receiver NodeRecord, snapshot PocketVolumeSnapshot, handoff PocketVolumeSnapshotHandoff, receipt PocketVolumeSnapshotHandoffReceipt) error {
	publicKey, err := base64.RawStdEncoding.DecodeString(receiver.PublicKey)
	if err != nil || len(publicKey) != ed25519.PublicKeySize {
		return errors.New("snapshot hand-off receiver has no valid public key")
	}
	signature, err := base64.RawStdEncoding.DecodeString(receipt.Signature)
	if err != nil || len(signature) != ed25519.SignatureSize {
		return errors.New("snapshot hand-off receipt signature is invalid")
	}
	if !ed25519.Verify(ed25519.PublicKey(publicKey), []byte(snapshotHandoffReceiptSigningPayload(snapshot, handoff, receipt.ReceivedAt)), signature) {
		return errors.New("snapshot hand-off receipt signature is invalid")
	}
	return nil
}

func verifySnapshotHandoffSource(source NodeRecord, snapshot PocketVolumeSnapshot, handoff PocketVolumeSnapshotHandoff) error {
	publicKey, err := base64.RawStdEncoding.DecodeString(source.PublicKey)
	if err != nil || len(publicKey) != ed25519.PublicKeySize {
		return errors.New("snapshot hand-off source has no valid public key")
	}
	signature, err := base64.RawStdEncoding.DecodeString(handoff.Signature)
	if err != nil || len(signature) != ed25519.SignatureSize {
		return errors.New("snapshot hand-off source signature is invalid")
	}
	signed := handoff
	signed.Status = PocketVolumeSnapshotHandoffRequested
	if !ed25519.Verify(ed25519.PublicKey(publicKey), []byte(snapshotHandoffSigningPayload(snapshot, signed)), signature) {
		return errors.New("snapshot hand-off source signature is invalid")
	}
	return nil
}

func verifySnapshotHandoffAttestation(target NodeRecord, snapshot PocketVolumeSnapshot, handoff PocketVolumeSnapshotHandoff, attestation PocketVolumeSnapshotHandoffAttestationInput) error {
	publicKey, err := base64.RawStdEncoding.DecodeString(target.PublicKey)
	if err != nil || len(publicKey) != ed25519.PublicKeySize {
		return errors.New("snapshot hand-off target has no valid public key")
	}
	signature, err := base64.RawStdEncoding.DecodeString(attestation.Signature)
	if err != nil || len(signature) != ed25519.SignatureSize {
		return errors.New("snapshot hand-off target attestation signature is invalid")
	}
	if !ed25519.Verify(ed25519.PublicKey(publicKey), []byte(snapshotHandoffAttestationSigningPayload(snapshot, handoff, attestation)), signature) {
		return errors.New("snapshot hand-off target attestation signature is invalid")
	}
	return nil
}

func (c *PocketController) snapshotEligibleVolume(volumeID string) (PocketRuntimeRecord, int, PocketVolumeRecord, error) {
	volume, err := c.store.GetPocketVolume(volumeID)
	if err != nil {
		return PocketRuntimeRecord{}, 0, PocketVolumeRecord{}, err
	}
	if volume.Driver != "xallet-local" || volume.Scope != "host" || volume.Transfer != "snapshot" {
		return PocketRuntimeRecord{}, 0, PocketVolumeRecord{}, errors.New("volume is not transferable-local XSI storage")
	}
	record, err := c.store.GetPocketRuntime(volume.ApplicationID)
	if err != nil {
		return PocketRuntimeRecord{}, 0, PocketVolumeRecord{}, err
	}
	if record.Status != PocketStopped && record.Status != PocketPlanned {
		return PocketRuntimeRecord{}, 0, PocketVolumeRecord{}, fmt.Errorf("%w: stop Pocket %s before snapshot operations", ErrPocketVolumeInUse, record.ID)
	}
	if len(record.Loads) != 0 || len(volume.Attachments) != 0 {
		return PocketRuntimeRecord{}, 0, PocketVolumeRecord{}, fmt.Errorf("%w: volume %s still has active attachments", ErrPocketVolumeInUse, volume.ID)
	}
	for index, candidate := range record.Volumes {
		if candidate.ID == volume.ID {
			return record, index, volume, nil
		}
	}
	return PocketRuntimeRecord{}, 0, PocketVolumeRecord{}, ErrPocketVolumeNotFound
}

func (c *PocketController) volumeSnapshotPath(snapshotID string) string {
	return filepath.Join(c.root, ".xallet", "storage", "snapshots", snapshotID+".tar.gz")
}

func (c *PocketController) removeVolumeSnapshots(volume PocketVolumeRecord) error {
	for _, snapshot := range volume.Snapshots {
		if err := os.Remove(c.volumeSnapshotPath(snapshot.ID)); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove volume snapshot %s: %w", snapshot.ID, err)
		}
	}
	return nil
}

func writeVolumeSnapshot(ctx context.Context, output io.Writer, root string) error {
	gzipWriter := gzip.NewWriter(output)
	tarWriter := tar.NewWriter(gzipWriter)
	writeErr := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if path == root {
			return nil
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("snapshot refuses symlink %q", path)
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return fmt.Errorf("snapshot refuses unsupported file %q", path)
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		header, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		header.Name = filepath.ToSlash(relative)
		if info.IsDir() {
			header.Name += "/"
		}
		if err := tarWriter.WriteHeader(header); err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		input, err := os.Open(path)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(tarWriter, input)
		closeErr := input.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
	closeTarErr := tarWriter.Close()
	closeGzipErr := gzipWriter.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeTarErr != nil {
		return closeTarErr
	}
	return closeGzipErr
}

func restoreVolumeSnapshot(ctx context.Context, archivePath, destination string) error {
	if err := ensureEmptyVolumeDirectory(destination); err != nil {
		return err
	}
	temporary, err := os.MkdirTemp(filepath.Dir(destination), ".restore-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temporary)
	archive, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer archive.Close()
	gzipReader, err := gzip.NewReader(archive)
	if err != nil {
		return fmt.Errorf("open volume snapshot: %w", err)
	}
	defer gzipReader.Close()
	tarReader := tar.NewReader(gzipReader)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		header, err := tarReader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("read volume snapshot: %w", err)
		}
		path, err := snapshotArchiveDestination(temporary, header.Name)
		if err != nil {
			return err
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(path, 0o700); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				return err
			}
			output, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(output, tarReader)
			closeErr := output.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		default:
			return fmt.Errorf("snapshot contains unsupported archive entry %q", header.Name)
		}
	}
	entries, err := os.ReadDir(temporary)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := os.Rename(filepath.Join(temporary, entry.Name()), filepath.Join(destination, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

func ensureEmptyVolumeDirectory(path string) error {
	if err := os.MkdirAll(path, 0o700); err != nil {
		return err
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return err
	}
	if len(entries) != 0 {
		return errors.New("volume restore requires an empty destination")
	}
	return nil
}

func snapshotArchiveDestination(root, name string) (string, error) {
	clean := filepath.Clean(filepath.FromSlash(name))
	if clean == "." || filepath.IsAbs(clean) || strings.HasPrefix(clean, ".."+string(filepath.Separator)) || clean == ".." {
		return "", fmt.Errorf("snapshot archive entry %q escapes destination", name)
	}
	path := filepath.Join(root, clean)
	relative, err := filepath.Rel(root, path)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("snapshot archive entry %q escapes destination", name)
	}
	return path, nil
}

func snapshotFileDigest(path string) (int64, string, error) {
	input, err := os.Open(path)
	if err != nil {
		return 0, "", err
	}
	defer input.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, input)
	if err != nil {
		return 0, "", err
	}
	return size, hex.EncodeToString(hash.Sum(nil)), nil
}
