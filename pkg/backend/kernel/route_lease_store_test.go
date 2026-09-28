package kernel

var _ RouteLeaseStore = routeLeaseStoreProbe{}

type routeLeaseStoreProbe struct{}

func (routeLeaseStoreProbe) GetRouteLease(string) (RouteLease, error)     { return RouteLease{}, nil }
func (routeLeaseStoreProbe) ListRouteLeases(string) ([]RouteLease, error) { return nil, nil }
func (routeLeaseStoreProbe) PutRouteLease(RouteLease) error               { return nil }
