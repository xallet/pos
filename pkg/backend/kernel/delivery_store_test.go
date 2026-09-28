package kernel

import (
	"testing"
	"time"
)

type deliveryStoreProbe struct{}

func (deliveryStoreProbe) ListDeliveries() ([]Delivery, error)   { return nil, nil }
func (deliveryStoreProbe) GetDelivery(string) (Delivery, error)  { return Delivery{}, nil }
func (deliveryStoreProbe) CreateDelivery(Delivery) (bool, error) { return false, nil }
func (deliveryStoreProbe) UpsertDelivery(Delivery) error         { return nil }
func (deliveryStoreProbe) ClaimNextDelivery(time.Time) (Delivery, bool, error) {
	return Delivery{}, false, nil
}

func TestDeliveryStoreIsAStableKernelBoundary(t *testing.T) {
	var _ DeliveryStore = deliveryStoreProbe{}
}
