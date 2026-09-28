package kernel

import "testing"

type operationStoreProbe struct{}

func (operationStoreProbe) CreateOperation(Operation) error { return nil }
func (operationStoreProbe) UpdateOperation(Operation) (bool, error) {
	return false, nil
}
func (operationStoreProbe) GetOperation(string) (Operation, error) { return Operation{}, nil }
func (operationStoreProbe) ListOperations(string, int) ([]Operation, error) {
	return nil, nil
}
func (operationStoreProbe) ListInFlightOperations() ([]Operation, error) { return nil, nil }

func TestOperationStoreIsAStableKernelBoundary(t *testing.T) {
	var _ OperationStore = operationStoreProbe{}
}
