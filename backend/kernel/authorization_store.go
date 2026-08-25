package kernel

// AuthorizationStore is the durable persistence boundary for grants and
// routes. The runtime still validates account ownership, trust, approval, and
// delivery effects; the kernel contract only exposes neutral authorization
// records and their route/grant join.
type AuthorizationStore interface {
	ListGrants() ([]Grant, error)
	GetGrant(id string) (Grant, error)
	PutGrant(Grant) (Grant, error)

	ListRoutes() ([]Route, error)
	GetRoute(id string) (Route, error)
	PutRoute(Route) (Route, error)
	ListEventRouteCandidates(entityID, accountLinkID string) ([]EventRouteCandidate, error)
}
