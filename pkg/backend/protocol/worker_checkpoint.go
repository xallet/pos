package protocol

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

// WorkerCheckpointProtocolVersion identifies the provider-neutral checkpoint
// value exchanged by a stateful Worker handoff. It is Package-owned state, not
// a process image, host path, credential, or provider-native API response.
const WorkerCheckpointProtocolVersion = "xallet.worker.checkpoint.v1"

// MaxWorkerCheckpointBytes bounds the value that can cross a handoff. Larger
// state belongs in a separately addressed, approved storage Package rather
// than an RPC envelope.
const MaxWorkerCheckpointBytes = 4 * 1024 * 1024

type WorkerCheckpoint struct {
	Protocol    string          `json:"protocol"`
	Version     string          `json:"version"`
	WorkerID    string          `json:"workerId"`
	PackageID   string          `json:"packageId"`
	ContentType string          `json:"contentType"`
	Digest      string          `json:"digest"`
	Data        json.RawMessage `json:"data"`
}

func NewWorkerCheckpoint(workerID, packageID, version string, data json.RawMessage) (WorkerCheckpoint, error) {
	value := WorkerCheckpoint{
		Protocol:    WorkerCheckpointProtocolVersion,
		Version:     strings.TrimSpace(version),
		WorkerID:    strings.TrimSpace(workerID),
		PackageID:   strings.TrimSpace(packageID),
		ContentType: "application/json",
		Data:        append(json.RawMessage(nil), data...),
	}
	value.Digest = WorkerCheckpointDigest(value.Data)
	if err := value.Validate(); err != nil {
		return WorkerCheckpoint{}, err
	}
	return value, nil
}

func WorkerCheckpointDigest(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func (checkpoint WorkerCheckpoint) Validate() error {
	if checkpoint.Protocol != WorkerCheckpointProtocolVersion {
		return fmt.Errorf("unsupported Worker checkpoint protocol %q", checkpoint.Protocol)
	}
	for label, value := range map[string]string{
		"version": checkpoint.Version, "Worker id": checkpoint.WorkerID, "Package id": checkpoint.PackageID,
		"content type": checkpoint.ContentType, "digest": checkpoint.Digest,
	} {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("Worker checkpoint %s is required", label)
		}
	}
	if checkpoint.ContentType != "application/json" {
		return fmt.Errorf("Worker checkpoint content type %q is unsupported", checkpoint.ContentType)
	}
	if len(checkpoint.Data) == 0 {
		return fmt.Errorf("Worker checkpoint data is required")
	}
	if len(checkpoint.Data) > MaxWorkerCheckpointBytes {
		return fmt.Errorf("Worker checkpoint data exceeds %d bytes", MaxWorkerCheckpointBytes)
	}
	if !json.Valid(checkpoint.Data) {
		return fmt.Errorf("Worker checkpoint data must be valid JSON")
	}
	if !strings.EqualFold(checkpoint.Digest, WorkerCheckpointDigest(checkpoint.Data)) {
		return fmt.Errorf("Worker checkpoint digest does not match data")
	}
	return nil
}

func CloneWorkerCheckpoint(value *WorkerCheckpoint) *WorkerCheckpoint {
	if value == nil {
		return nil
	}
	clone := *value
	clone.Data = append(json.RawMessage(nil), value.Data...)
	return &clone
}
