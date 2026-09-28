package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	packageprotocol "github.com/xallet/xallet/protocol"
	gateprotocol "github.com/xallet/xallet/protocol/gateway"
	hostprotocol "github.com/xallet/xallet/protocol/host"
	pluginprotocol "github.com/xallet/xallet/protocol/plugin"
)

const applicationGatewayPackageCapability = "gateway.application"

var ErrApplicationGatewayPackageUnavailable = errors.New("application gateway Organizer Package is not provided by the active composition")

// packageApplicationGateway adapts the kernel-owned Pocket plan to the
// selected Organizer Package. It contains no listener or forwarding code.
type packageApplicationGateway struct {
	plugin     PluginInvoker
	packageID  string
	nodeID     string
	supervisor *Supervisor

	mu      sync.Mutex
	cursors map[string]uint64
	audit   func(PocketGatewayAuditEvent)
}

func newPackageApplicationGateway(plugin PluginInvoker, packageID, nodeID string, supervisor *Supervisor) ApplicationGateway {
	if plugin == nil || strings.TrimSpace(packageID) == "" || supervisor == nil {
		return unavailableApplicationGateway{}
	}
	return &packageApplicationGateway{
		plugin: plugin, packageID: strings.TrimSpace(packageID), nodeID: strings.TrimSpace(nodeID), supervisor: supervisor,
		cursors: map[string]uint64{},
	}
}

func (adapter *packageApplicationGateway) SetAuditSink(sink func(PocketGatewayAuditEvent)) {
	if adapter == nil {
		return
	}
	adapter.mu.Lock()
	adapter.audit = sink
	adapter.mu.Unlock()
}

func (adapter *packageApplicationGateway) Prepare(ctx context.Context, plan PocketPlan) (PocketPlan, error) {
	if len(plan.Routes) == 0 {
		return plan, nil
	}
	input, err := gatewayRequestForPlan(plan, gateprotocol.OperationPrepare)
	if err != nil {
		return PocketPlan{}, err
	}
	invocation, err := adapter.invocation(input, pluginprotocol.OperationApply, []string{
		applicationGatewayPackageCapability, "gateway.application.listen", string(hostprotocol.CapabilityNetworkListen),
	})
	if err != nil {
		return PocketPlan{}, err
	}
	for _, route := range input.Routes {
		listenerPort := route.GatewayPort
		if listenerPort == 0 {
			listenerPort = route.RequestedPort
		}
		invocation, err = adapter.supervisor.enforceInvocationHostCapability(ctx, invocation, hostprotocol.CapabilityNetworkListen, func(value *hostprotocol.EnforcementRequest) {
			value.Network = &hostprotocol.NetworkIntent{Operation: "listen", Protocol: "tcp", Host: "0.0.0.0", Port: listenerPort, Scope: hostprotocol.NetworkScopeApplication}
		})
		if err != nil {
			return PocketPlan{}, fmt.Errorf("authorize application route listener %s.%s: %w", route.ServiceID, route.Endpoint, err)
		}
		if gatewayRouteNeedsBackendAllocation(route) {
			invocation, err = adapter.supervisor.enforceInvocationHostCapability(ctx, invocation, hostprotocol.CapabilityNetworkListen, func(value *hostprotocol.EnforcementRequest) {
				value.Network = &hostprotocol.NetworkIntent{Operation: "listen", Protocol: "tcp", Host: "127.0.0.1", Port: 0, Scope: hostprotocol.NetworkScopeApplication}
			})
			if err != nil {
				return PocketPlan{}, fmt.Errorf("authorize application route backend allocation %s.%s: %w", route.ServiceID, route.Endpoint, err)
			}
		}
	}
	response, err := adapter.invoke(ctx, invocation, input)
	if err != nil {
		return PocketPlan{}, err
	}
	updated, err := applyGatewayPreparation(plan, input, response)
	if err != nil {
		return PocketPlan{}, err
	}
	adapter.mu.Lock()
	delete(adapter.cursors, plan.PocketID)
	adapter.mu.Unlock()
	adapter.emit(response.Events)
	return updated, nil
}

func (adapter *packageApplicationGateway) Activate(ctx context.Context, plan PocketPlan) error {
	if len(plan.Routes) == 0 {
		return nil
	}
	input, err := gatewayRequestForPlan(plan, gateprotocol.OperationActivate)
	if err != nil {
		return err
	}
	invocation, err := adapter.invocation(input, pluginprotocol.OperationApply, []string{
		applicationGatewayPackageCapability, string(hostprotocol.CapabilityNetworkConnect),
	})
	if err != nil {
		return err
	}
	for _, route := range input.Routes {
		for _, port := range route.BackendPorts {
			backendPort := port
			invocation, err = adapter.supervisor.enforceInvocationHostCapability(ctx, invocation, hostprotocol.CapabilityNetworkConnect, func(value *hostprotocol.EnforcementRequest) {
				value.Network = &hostprotocol.NetworkIntent{Operation: "connect", Protocol: "tcp", Host: "127.0.0.1", Port: backendPort}
			})
			if err != nil {
				return fmt.Errorf("authorize application route upstream %s.%s: %w", route.ServiceID, route.Endpoint, err)
			}
		}
	}
	response, err := adapter.invoke(ctx, invocation, input)
	if err != nil {
		return err
	}
	if !response.Running {
		return errors.New("application gateway Organizer did not activate the declared routes")
	}
	adapter.emit(response.Events)
	return nil
}

func (adapter *packageApplicationGateway) Stop(ctx context.Context, applicationID string) error {
	input := gateprotocol.NewRequest(gatewayRequestID(applicationID, gateprotocol.OperationStop), gateprotocol.OperationStop, applicationID)
	invocation, err := adapter.invocation(input, pluginprotocol.OperationRemove, []string{applicationGatewayPackageCapability})
	if err != nil {
		return err
	}
	response, err := adapter.invoke(ctx, invocation, input)
	if err != nil {
		return err
	}
	adapter.mu.Lock()
	delete(adapter.cursors, applicationID)
	adapter.mu.Unlock()
	adapter.emit(response.Events)
	return nil
}

func (adapter *packageApplicationGateway) Has(ctx context.Context, applicationID string) (bool, error) {
	response, err := adapter.observe(ctx, applicationID)
	if err != nil {
		return false, err
	}
	return response.Running, nil
}

func (adapter *packageApplicationGateway) Stats(ctx context.Context, applicationID, serviceID, endpoint string) (PocketGatewayRouteStats, error) {
	response, err := adapter.observe(ctx, applicationID)
	if err != nil {
		return PocketGatewayRouteStats{}, err
	}
	for _, route := range response.Routes {
		if route.ServiceID == serviceID && route.Endpoint == endpoint {
			return PocketGatewayRouteStats{Connections: route.Connections, DialFailures: route.DialFailures, Rejected: route.Rejected}, nil
		}
	}
	return PocketGatewayRouteStats{}, nil
}

func (adapter *packageApplicationGateway) Close(ctx context.Context) error {
	return adapter.Stop(ctx, "")
}

func (adapter *packageApplicationGateway) observe(ctx context.Context, applicationID string) (gateprotocol.Response, error) {
	adapter.mu.Lock()
	after := adapter.cursors[applicationID]
	adapter.mu.Unlock()
	input := gateprotocol.NewRequest(gatewayRequestID(applicationID, gateprotocol.OperationObserve), gateprotocol.OperationObserve, applicationID)
	input.AfterEventSequence = after
	invocation, err := adapter.invocation(input, pluginprotocol.OperationObserve, []string{applicationGatewayPackageCapability})
	if err != nil {
		return gateprotocol.Response{}, err
	}
	response, err := adapter.invoke(ctx, invocation, input)
	if err != nil {
		return gateprotocol.Response{}, err
	}
	adapter.mu.Lock()
	if response.NextEventSequence > adapter.cursors[applicationID] {
		adapter.cursors[applicationID] = response.NextEventSequence
	}
	adapter.mu.Unlock()
	adapter.emit(response.Events)
	return response, nil
}

func (adapter *packageApplicationGateway) invocation(input gateprotocol.Request, operation string, capabilities []string) (PluginInvocation, error) {
	if adapter == nil || adapter.plugin == nil || adapter.supervisor == nil {
		return PluginInvocation{}, ErrApplicationGatewayPackageUnavailable
	}
	payload, err := json.Marshal(input)
	if err != nil {
		return PluginInvocation{}, fmt.Errorf("encode application gateway request: %w", err)
	}
	applicationID := strings.TrimSpace(input.ApplicationID)
	loadID := "gateway"
	if applicationID != "" {
		loadID += ":" + applicationID
	}
	invocation := PluginInvocation{
		Operation: operation, RequestID: input.RequestID, Kind: pluginprotocol.KindOrganizer,
		PackageID: adapter.packageID, NodeID: adapter.nodeID, PocketID: applicationID, ItemID: "gateway",
		Load:   Manifest{ID: loadID, ItemID: "gateway", ServiceID: adapter.packageID},
		Driver: &Driver{Component: "application-gateway"}, CapabilityContext: append([]string(nil), capabilities...), Intent: payload,
	}
	return admitPackageInvocation(invocation, adapter.plugin, packageprotocol.RoleOrganizer)
}

func (adapter *packageApplicationGateway) invoke(ctx context.Context, invocation PluginInvocation, input gateprotocol.Request) (gateprotocol.Response, error) {
	result, err := adapter.plugin.Invoke(ctx, invocation)
	if err != nil {
		return gateprotocol.Response{}, fmt.Errorf("invoke application gateway Organizer: %w", err)
	}
	var response gateprotocol.Response
	if err := json.Unmarshal(result.Payload, &response); err != nil {
		return gateprotocol.Response{}, errors.New("application gateway Organizer returned an invalid response")
	}
	if err := response.Validate(input); err != nil {
		return gateprotocol.Response{}, fmt.Errorf("application gateway Organizer response: %w", err)
	}
	if !response.OK {
		return gateprotocol.Response{}, errors.New("application gateway Organizer did not accept the request")
	}
	return response, nil
}

func (adapter *packageApplicationGateway) emit(events []gateprotocol.Event) {
	if adapter == nil || len(events) == 0 {
		return
	}
	adapter.mu.Lock()
	sink := adapter.audit
	adapter.mu.Unlock()
	if sink == nil {
		return
	}
	for _, event := range events {
		sink(PocketGatewayAuditEvent{
			Kind: event.Kind, ApplicationID: event.ApplicationID, ServiceID: event.ServiceID, Endpoint: event.Endpoint,
			Visibility: event.Visibility, OccurredAt: event.OccurredAt,
		})
	}
}

func gatewayRequestForPlan(plan PocketPlan, operation string) (gateprotocol.Request, error) {
	input := gateprotocol.NewRequest(gatewayRequestID(plan.PocketID, operation), operation, plan.PocketID)
	replicas := map[string]int{}
	for _, item := range plan.Items {
		replicas[item.ItemID] = item.Replicas
	}
	routes := map[string]gateprotocol.Route{}
	for _, route := range plan.Routes {
		key := route.ToService + "\x00" + route.Endpoint
		if existing, found := routes[key]; found {
			if existing.RequestedPort == 0 {
				existing.RequestedPort = route.RequestedPort
			}
			if existing.GatewayPort == 0 {
				existing.GatewayPort = route.GatewayPort
			}
			if len(existing.BackendPorts) == 0 && len(route.BackendPorts) > 0 {
				existing.BackendPorts = append([]int(nil), route.BackendPorts...)
			}
			routes[key] = existing
			continue
		}
		backendPorts := append([]int(nil), route.BackendPorts...)
		if len(backendPorts) != replicas[route.ToService] {
			backendPorts = nil
		}
		routes[key] = gateprotocol.Route{
			ServiceID: route.ToService, Endpoint: route.Endpoint, Protocol: route.Protocol, Visibility: route.Visibility,
			RequestedPort: route.RequestedPort, GatewayPort: route.GatewayPort, BackendPorts: backendPorts, Replicas: replicas[route.ToService],
		}
	}
	keys := make([]string, 0, len(routes))
	for key := range routes {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		input.Routes = append(input.Routes, routes[key])
	}
	if err := input.Validate(); err != nil {
		return gateprotocol.Request{}, err
	}
	return input, nil
}

func applyGatewayPreparation(plan PocketPlan, input gateprotocol.Request, response gateprotocol.Response) (PocketPlan, error) {
	requested := make(map[string]struct{}, len(input.Routes))
	for _, route := range input.Routes {
		requested[route.ServiceID+"\x00"+route.Endpoint] = struct{}{}
	}
	statuses := map[string]gateprotocol.RouteStatus{}
	for _, status := range response.Routes {
		key := status.ServiceID + "\x00" + status.Endpoint
		if _, wanted := requested[key]; !wanted {
			return PocketPlan{}, fmt.Errorf("application gateway returned an unexpected route %s.%s", status.ServiceID, status.Endpoint)
		}
		if _, exists := statuses[key]; exists {
			return PocketPlan{}, fmt.Errorf("application gateway returned a duplicate route %s.%s", status.ServiceID, status.Endpoint)
		}
		statuses[key] = status
	}
	if len(statuses) != len(requested) {
		return PocketPlan{}, errors.New("application gateway omitted one or more declared routes")
	}
	updated := plan
	updated.Routes = append([]PlannedRoute(nil), plan.Routes...)
	for index := range updated.Routes {
		route := &updated.Routes[index]
		status, found := statuses[route.ToService+"\x00"+route.Endpoint]
		if !found {
			return PocketPlan{}, fmt.Errorf("application gateway omitted route %s.%s", route.ToService, route.Endpoint)
		}
		expected := 0
		for _, item := range plan.Items {
			if item.ItemID == route.ToService {
				expected = item.Replicas
				break
			}
		}
		if status.GatewayPort < 1 || len(status.BackendPorts) != expected {
			return PocketPlan{}, fmt.Errorf("application gateway returned invalid ports for route %s.%s", route.ToService, route.Endpoint)
		}
		route.GatewayPort = status.GatewayPort
		route.BackendPorts = append([]int(nil), status.BackendPorts...)
		route.URL = fmt.Sprintf("%s://%s:%d", route.Protocol, route.Hostname, route.GatewayPort)
	}
	return updated, nil
}

func gatewayRouteNeedsBackendAllocation(route gateprotocol.Route) bool {
	if len(route.BackendPorts) != route.Replicas {
		return true
	}
	for _, port := range route.BackendPorts {
		if port == 0 {
			return true
		}
	}
	return false
}

func gatewayRequestID(applicationID, operation string) string {
	if strings.TrimSpace(applicationID) == "" {
		return "gateway:all:" + operation
	}
	return "gateway:" + applicationID + ":" + operation
}

type unavailableApplicationGateway struct{}

func (unavailableApplicationGateway) SetAuditSink(func(PocketGatewayAuditEvent)) {}
func (unavailableApplicationGateway) Prepare(context.Context, PocketPlan) (PocketPlan, error) {
	return PocketPlan{}, ErrApplicationGatewayPackageUnavailable
}
func (unavailableApplicationGateway) Activate(context.Context, PocketPlan) error {
	return ErrApplicationGatewayPackageUnavailable
}
func (unavailableApplicationGateway) Stop(context.Context, string) error {
	return ErrApplicationGatewayPackageUnavailable
}
func (unavailableApplicationGateway) Has(context.Context, string) (bool, error) {
	return false, ErrApplicationGatewayPackageUnavailable
}
func (unavailableApplicationGateway) Stats(context.Context, string, string, string) (PocketGatewayRouteStats, error) {
	return PocketGatewayRouteStats{}, ErrApplicationGatewayPackageUnavailable
}
func (unavailableApplicationGateway) Close(context.Context) error {
	return nil
}

var _ ApplicationGateway = (*packageApplicationGateway)(nil)
var _ ApplicationGateway = unavailableApplicationGateway{}
