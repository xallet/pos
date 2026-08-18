package runtime

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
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

	snapshot := PocketVolumeSnapshot{ID: uuid.NewString(), VolumeID: volume.ID, CreatedAt: time.Now().UTC()}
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
	volume.UpdatedAt = time.Now().UTC()
	record.Volumes[volumeIndex] = volume
	if _, err := c.store.SetPocketVolumes(record.ID, record.Volumes); err != nil {
		return PocketVolumeSnapshot{}, err
	}
	c.auditApplicationVolume("APPLICATION_VOLUME_SNAPSHOT_RESTORED", volume, map[string]any{"snapshotId": snapshot.ID, "sha256": snapshot.SHA256})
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
	snapshotHandoffLifetime           = 10 * time.Minute
)

type PocketVolumeSnapshotHandoffInput struct {
	TargetComputerNodeID string `json:"targetComputerNodeId"`
	ReceiverNodeID       string `json:"receiverNodeId,omitempty"`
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
	if requireHost && !nodeHasRole(node, NodeRoleHost) {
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
		handoff.ID, handoff.SnapshotID, snapshot.VolumeID, snapshot.SHA256, fmt.Sprintf("%d", snapshot.SizeBytes),
		handoff.SourceComputerNodeID, handoff.TargetComputerNodeID, handoff.ReceiverNodeID,
		handoff.ReceiverCapability, string(handoff.Status), handoff.ExpiresAt.UTC().Format(time.RFC3339Nano),
	}, "\x00")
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
