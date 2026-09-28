package runtime

import (
	"context"
	"fmt"
	"strconv"
)

// ApplicationGateway is the narrow runtime boundary for application ingress.
// The kernel retains Pocket planning, approvals, durable route leases, and
// route URL projection. The selected implementation owns only listener and
// forwarding mechanics.
type ApplicationGateway interface {
	SetAuditSink(func(PocketGatewayAuditEvent))
	Prepare(context.Context, PocketPlan) (PocketPlan, error)
	Activate(context.Context, PocketPlan) error
	Stop(context.Context, string) error
	Has(context.Context, string) (bool, error)
	Stats(context.Context, string, string, string) (PocketGatewayRouteStats, error)
	Close(context.Context) error
}

type directApplicationGateway struct{ gateway *PocketGateway }

func newDirectApplicationGateway(gateway *PocketGateway) ApplicationGateway {
	if gateway == nil {
		gateway = NewPocketGateway()
	}
	return &directApplicationGateway{gateway: gateway}
}

func (adapter *directApplicationGateway) SetAuditSink(sink func(PocketGatewayAuditEvent)) {
	if adapter != nil && adapter.gateway != nil {
		adapter.gateway.SetAuditSink(sink)
	}
}

func (adapter *directApplicationGateway) Prepare(_ context.Context, plan PocketPlan) (PocketPlan, error) {
	if adapter == nil || adapter.gateway == nil {
		return PocketPlan{}, fmt.Errorf("application gateway is unavailable")
	}
	return adapter.gateway.Prepare(plan)
}

// Activate is a no-op for the direct development gateway, which retains the
// former behavior of serving as soon as it has prepared its listeners.
func (adapter *directApplicationGateway) Activate(context.Context, PocketPlan) error { return nil }

func (adapter *directApplicationGateway) Stop(_ context.Context, applicationID string) error {
	if adapter != nil && adapter.gateway != nil {
		adapter.gateway.Stop(applicationID)
	}
	return nil
}

func (adapter *directApplicationGateway) Has(_ context.Context, applicationID string) (bool, error) {
	return adapter != nil && adapter.gateway != nil && adapter.gateway.Has(applicationID), nil
}

func (adapter *directApplicationGateway) Stats(_ context.Context, applicationID, serviceID, endpoint string) (PocketGatewayRouteStats, error) {
	if adapter == nil || adapter.gateway == nil {
		return PocketGatewayRouteStats{}, fmt.Errorf("application gateway is unavailable")
	}
	return adapter.gateway.Stats(applicationID, serviceID, endpoint), nil
}

func (adapter *directApplicationGateway) Close(context.Context) error {
	if adapter != nil && adapter.gateway != nil {
		adapter.gateway.Close()
	}
	return nil
}

// applicationGatewayEndpoints is pure plan projection. It intentionally does
// not ask a Package for native state: the kernel persists the allocated ports
// returned by Prepare and supplies them to the selected Container Manager.
func applicationGatewayEndpoints(plan PocketPlan, serviceID string, replica int, endpoints map[string]EndpointSpec) map[string]EndpointSpec {
	resolved := cloneEndpointSpecs(endpoints)
	for endpointName, endpoint := range resolved {
		for _, route := range plan.Routes {
			if route.ToService != serviceID || route.Endpoint != endpointName || replica < 1 || replica > len(route.BackendPorts) {
				continue
			}
			endpoint.Published = route.BackendPorts[replica-1]
			endpoint.Visibility = "private"
			resolved[endpointName] = endpoint
			break
		}
	}
	return resolved
}

func applicationGatewayRoutePort(route PlannedRoute) int {
	if route.GatewayPort > 0 {
		return route.GatewayPort
	}
	return route.RequestedPort
}

func applicationGatewayRouteAddress(route PlannedRoute) string {
	return "0.0.0.0:" + strconv.Itoa(applicationGatewayRoutePort(route))
}

var _ ApplicationGateway = (*directApplicationGateway)(nil)
