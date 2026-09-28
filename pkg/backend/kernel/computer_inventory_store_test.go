package kernel

var _ ComputerInventoryStore = computerInventoryStoreProbe{}

type computerInventoryStoreProbe struct{}

func (computerInventoryStoreProbe) GetComputerInventory(string) (ComputerInventoryRecord, error) {
	return ComputerInventoryRecord{}, nil
}

func (computerInventoryStoreProbe) ListComputerInventories() ([]ComputerInventoryRecord, error) {
	return nil, nil
}

func (computerInventoryStoreProbe) PutComputerInventory(ComputerInventoryRecord) error {
	return nil
}
