package kernel

import "context"

// ControlEventStore is the persistence boundary consumed by the control
// surface for durable control-event cursors. The implementation may be the
// runtime snapshot store, SQLite, or a remote sync adapter; the kernel-facing
// API stays independent of that choice.
type ControlEventStore interface {
	ListControlEvents(afterID string, limit int) []ControlEvent
	WaitForControlEvents(context.Context, string, int) ([]ControlEvent, error)
	IngestControlEvents(SyncEventBatchInput) (SyncEventBatchResult, error)
}
