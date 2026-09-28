package kernel

import "time"

// EventStore is the durable persistence boundary for normalized event
// identity, observations, channel replay, and quarantine. Adapters own the
// serialization and database mechanics; routing policy remains in the kernel
// and provider transport remains outside it.
type EventStore interface {
	AppendCanonicalEvent(CanonicalEvent) (bool, error)
	AppendEventObservation(EventObservation) (bool, error)
	AppendChannelEvent(event ChannelEvent, accountLinkID string) (bool, error)

	ListCanonicalEvents(limit int) ([]CanonicalEvent, error)
	GetCanonicalEvent(contentID string) (CanonicalEvent, error)
	ListEventObservations(contentID string) ([]EventObservation, error)

	PutQuarantinedEvent(QuarantinedEvent) (bool, error)
	ListQuarantinedEvents() ([]QuarantinedEvent, error)
	GetUnresolvedQuarantinedEvent(eventID string) (QuarantinedEvent, error)
	ResolveQuarantinedEvent(eventID string, resolvedAt time.Time) error
}
