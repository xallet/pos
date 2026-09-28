package kernel

// AuthorizationStore is the durable persistence boundary for Grants and
// Routes. Kernel policy validates their account scope, lifecycle, and delivery
// matching; the runtime adapter resolves and stores neutral records and owns
// no provider-account authorization rules.
type AuthorizationStore interface {
	ListGrants() ([]Grant, error)
	GetGrant(id string) (Grant, error)
	PutGrant(Grant) (Grant, error)

	ListRoutes() ([]Route, error)
	GetRoute(id string) (Route, error)
	PutRoute(Route) (Route, error)
	ListEventRouteCandidates(entityID, accountLinkID string) ([]EventRouteCandidate, error)
}
