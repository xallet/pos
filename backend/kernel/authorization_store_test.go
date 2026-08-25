package kernel

import "testing"

type authorizationStoreProbe struct{}

func (authorizationStoreProbe) ListGrants() ([]Grant, error)   { return nil, nil }
func (authorizationStoreProbe) GetGrant(string) (Grant, error) { return Grant{}, nil }
func (authorizationStoreProbe) PutGrant(Grant) (Grant, error)  { return Grant{}, nil }
func (authorizationStoreProbe) ListRoutes() ([]Route, error)   { return nil, nil }
func (authorizationStoreProbe) GetRoute(string) (Route, error) { return Route{}, nil }
func (authorizationStoreProbe) PutRoute(Route) (Route, error)  { return Route{}, nil }
func (authorizationStoreProbe) ListEventRouteCandidates(string, string) ([]EventRouteCandidate, error) {
	return nil, nil
}

func TestAuthorizationStoreIsAStableKernelBoundary(t *testing.T) {
	var _ AuthorizationStore = authorizationStoreProbe{}
}
