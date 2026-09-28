package kernel

import "time"

// DeliveryStore is the durable boundary for delivery records and work
// claiming. Kernel policy owns approval transitions, endpoint selection, and
// bounded retry outcomes. Signing, selected Package invocation, Host Broker
// enforcement, and network execution remain runtime/Package effects around
// this store.
type DeliveryStore interface {
	ListDeliveries() ([]Delivery, error)
	GetDelivery(id string) (Delivery, error)
	CreateDelivery(Delivery) (bool, error)
	UpsertDelivery(Delivery) error
	ClaimNextDelivery(now time.Time) (Delivery, bool, error)
}
