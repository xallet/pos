package kernel

// AuditStore is the durable persistence boundary for normalized audit
// entries. Policy decides when an action is auditable; this contract only
// stores and reads the resulting neutral record.
type AuditStore interface {
	ListAuditEntries(entityID string, limit int) ([]AuditEntry, error)
	AppendAuditEntry(AuditEntry) error
}
