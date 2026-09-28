package kernel

import "time"

// AuditEntry is the normalized durable record of an authorized operation or
// state transition. Provider-native diagnostics and secret material do not
// belong in the audit record.
type AuditEntry struct {
	ID         string         `json:"id"`
	EntityID   string         `json:"entityId"`
	Kind       string         `json:"kind"`
	ResourceID string         `json:"resourceId,omitempty"`
	Details    map[string]any `json:"details,omitempty"`
	OccurredAt time.Time      `json:"occurredAt"`
}
