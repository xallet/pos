package kernel

import "time"

// DeliveryStore is the durable boundary for delivery records and work
// claiming. Approval transitions, endpoint selection, signing, retry policy,
// and network execution remain runtime behavior around this store.
type DeliveryStore interface {
	ListDeliveries() ([]Delivery, error)
	GetDelivery(id string) (Delivery, error)
	CreateDelivery(Delivery) (bool, error)
	UpsertDelivery(Delivery) error
	ClaimNextDelivery(now time.Time) (Delivery, bool, error)
}
