// Package worker defines the provider-neutral event contract emitted by a
// Worker Package after it performs user or service work.
package worker

import (
	"fmt"
	"strings"
	"time"
)

const Version = "xallet.worker.event.v1"

// Event is the safe event projection that may cross from a Worker Package
// into xalletd. Commands, paths, process handles, credentials, and raw native
// output do not belong in this contract.
type Event struct {
	Protocol   string         `json:"protocol"`
	ID         string         `json:"id"`
	Type       string         `json:"type"`
	PackageID  string         `json:"packageId"`
	WorkerID   string         `json:"workerId"`
	LoadID     string         `json:"loadId,omitempty"`
	Status     string         `json:"status,omitempty"`
	Message    string         `json:"message,omitempty"`
	Payload    map[string]any `json:"payload,omitempty"`
	OccurredAt time.Time      `json:"occurredAt"`
}

func NewEvent(id, eventType, packageID, workerID, status, message string, occurredAt time.Time, payload map[string]any) Event {
	if occurredAt.IsZero() {
		occurredAt = time.Now().UTC()
	}
	return Event{
		Protocol: Version, ID: strings.TrimSpace(id), Type: strings.TrimSpace(eventType),
		PackageID: strings.TrimSpace(packageID), WorkerID: strings.TrimSpace(workerID),
		Status: strings.TrimSpace(status), Message: strings.TrimSpace(message),
		Payload: clonePayload(payload), OccurredAt: occurredAt.UTC(),
	}
}

func (event Event) Validate() error {
	if event.Protocol != Version {
		return fmt.Errorf("unsupported Worker event protocol %q", event.Protocol)
	}
	if strings.TrimSpace(event.ID) == "" {
		return fmt.Errorf("Worker event id is required")
	}
	if strings.TrimSpace(event.Type) == "" {
		return fmt.Errorf("Worker event type is required")
	}
	if strings.TrimSpace(event.PackageID) == "" {
		return fmt.Errorf("Worker event Package id is required")
	}
	if strings.TrimSpace(event.WorkerID) == "" {
		return fmt.Errorf("Worker event Worker id is required")
	}
	if event.OccurredAt.IsZero() {
		return fmt.Errorf("Worker event occurrence time is required")
	}
	return nil
}

func clonePayload(value map[string]any) map[string]any {
	if len(value) == 0 {
		return nil
	}
	clone := make(map[string]any, len(value))
	for key, item := range value {
		clone[key] = item
	}
	return clone
}
