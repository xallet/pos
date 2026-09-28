package nodecontrol

import (
	"fmt"
	"strings"
	"time"
)

// VolumeSnapshotHandoffAttestationRequest carries the privacy-safe result of
// a target Computer importing or restoring a source snapshot. It contains no
// archive bytes, paths, transport credentials, or provider artifact IDs.
// Mutual TLS binds Attestation.ComputerNodeID to the Node issuing this
// request; the source still verifies the durable attestation signature before
// it advances the handoff state.
type VolumeSnapshotHandoffAttestationRequest struct {
	VolumeID    string                           `json:"volumeId"`
	SnapshotID  string                           `json:"snapshotId"`
	HandoffID   string                           `json:"handoffId"`
	Attestation VolumeSnapshotHandoffAttestation `json:"attestation"`
}

// VolumeSnapshotHandoffAttestation is the neutral wire projection of the
// target Computer's signed import or restore statement.
type VolumeSnapshotHandoffAttestation struct {
	Stage          string    `json:"stage"`
	ComputerNodeID string    `json:"computerNodeId"`
	TargetVolumeID string    `json:"targetVolumeId"`
	OccurredAt     time.Time `json:"occurredAt"`
	Signature      string    `json:"signature"`
}

func (request VolumeSnapshotHandoffAttestationRequest) Validate() error {
	if strings.TrimSpace(request.VolumeID) == "" {
		return fmt.Errorf("snapshot handoff volume ID is required")
	}
	if strings.TrimSpace(request.SnapshotID) == "" {
		return fmt.Errorf("snapshot handoff snapshot ID is required")
	}
	if strings.TrimSpace(request.HandoffID) == "" {
		return fmt.Errorf("snapshot handoff ID is required")
	}
	if request.Attestation.Stage != "imported" && request.Attestation.Stage != "restored" {
		return fmt.Errorf("snapshot handoff attestation stage must be imported or restored")
	}
	if strings.TrimSpace(request.Attestation.ComputerNodeID) == "" {
		return fmt.Errorf("snapshot handoff attestation Computer Node ID is required")
	}
	if strings.TrimSpace(request.Attestation.TargetVolumeID) == "" {
		return fmt.Errorf("snapshot handoff attestation target volume ID is required")
	}
	if request.Attestation.OccurredAt.IsZero() {
		return fmt.Errorf("snapshot handoff attestation time is required")
	}
	if strings.TrimSpace(request.Attestation.Signature) == "" {
		return fmt.Errorf("snapshot handoff attestation signature is required")
	}
	return nil
}
