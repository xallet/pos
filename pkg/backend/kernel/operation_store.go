package kernel

// OperationStore is the durable persistence boundary for user-visible
// control-plane operations. Runtime policy supplies the operation state and
// transition semantics; this contract stores the normalized record.
type OperationStore interface {
	CreateOperation(Operation) error
	UpdateOperation(Operation) (bool, error)
	GetOperation(id string) (Operation, error)
	ListOperations(entityID string, limit int) ([]Operation, error)
	ListInFlightOperations() ([]Operation, error)
}
