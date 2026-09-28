package nodecontrol

import (
	"testing"
	"time"
)

func TestVolumeSnapshotHandoffAttestationRequestValidates(t *testing.T) {
	request := VolumeSnapshotHandoffAttestationRequest{
		VolumeID: "volume-1", SnapshotID: "snapshot-1", HandoffID: "handoff-1",
		Attestation: VolumeSnapshotHandoffAttestation{
			Stage: "imported", ComputerNodeID: "target-node", TargetVolumeID: "target-volume",
			OccurredAt: time.Now().UTC(), Signature: "signature",
		},
	}
	if err := request.Validate(); err != nil {
		t.Fatalf("valid snapshot handoff attestation: %v", err)
	}
	request.Attestation.Stage = "received"
	if err := request.Validate(); err == nil {
		t.Fatal("unsupported snapshot handoff attestation stage must be rejected")
	}
}
