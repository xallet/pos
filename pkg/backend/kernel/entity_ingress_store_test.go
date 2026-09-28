package kernel

var _ EntityIngressStore = entityIngressStoreProbe{}

type entityIngressStoreProbe struct{}

func (entityIngressStoreProbe) GetEntityIngress(string) (EntityIngressRecord, error) {
	return EntityIngressRecord{}, nil
}

func (entityIngressStoreProbe) ListEntityIngresses() ([]EntityIngressRecord, error) {
	return nil, nil
}

func (entityIngressStoreProbe) PutEntityIngress(EntityIngressRecord) error { return nil }
