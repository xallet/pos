package kernel

// ObservationGrantStore is the durable persistence boundary for Package
// observation Grants. Kernel policy evaluates trust, composition selection,
// ownership, and scope; this contract stores the neutral record and lookup.
type ObservationGrantStore interface {
	GetObservationGrant(id string) (ObservationGrant, error)
	FindObservationGrant(entityID, packageID, nodeID string) (ObservationGrant, error)
	ListObservationGrants(entityID string) ([]ObservationGrant, error)
	PutObservationGrant(ObservationGrant) error
}
