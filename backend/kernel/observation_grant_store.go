package kernel

// ObservationGrantStore is the durable persistence boundary for Package
// observation grants. Runtime policy evaluates trust and active composition;
// this contract stores the neutral grant record and scope lookup.
type ObservationGrantStore interface {
	GetObservationGrant(id string) (ObservationGrant, error)
	FindObservationGrant(entityID, packageID, nodeID string) (ObservationGrant, error)
	ListObservationGrants(entityID string) ([]ObservationGrant, error)
	PutObservationGrant(ObservationGrant) error
}
