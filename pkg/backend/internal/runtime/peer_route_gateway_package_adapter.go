package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	packageprotocol "github.com/xallet/xallet/protocol"
	hostprotocol "github.com/xallet/xallet/protocol/host"
	peerroute "github.com/xallet/xallet/protocol/peerroute"
	pluginprotocol "github.com/xallet/xallet/protocol/plugin"
	secretdelivery "github.com/xallet/xallet/protocol/secretdelivery"
)

const (
	peerRouteGatewayPackageID  = "xallet.io/peer-route-gateway"
	peerRoutePackageCallWindow = 10 * time.Second
)

var ErrPeerRouteGatewayPackageUnavailable = errors.New("peer-route Organizer Package is not provided by the active composition")

type packagePeerRouteGateway struct {
	plugin     PluginInvoker
	packageID  string
	nodeID     string
	supervisor *Supervisor

	mu     sync.Mutex
	routes map[string]packagePeerRouteBinding
}

type packagePeerRouteBinding struct {
	binding  PeerRouteBinding
	pocketID string
	itemID   string
}

func newPackagePeerRouteGateway(plugin PluginInvoker, packageID, nodeID string, supervisor *Supervisor) PeerRouteGateway {
	if plugin == nil || strings.TrimSpace(packageID) == "" || supervisor == nil || supervisor.secretDelivery == nil || supervisor.peerRouteFacade == nil {
		return unavailablePeerRouteGateway{}
	}
	return &packagePeerRouteGateway{
		plugin: plugin, packageID: strings.TrimSpace(packageID), nodeID: strings.TrimSpace(nodeID), supervisor: supervisor,
		routes: map[string]packagePeerRouteBinding{},
	}
}

func (gateway *packagePeerRouteGateway) Bind(control *ControlPlane, lease RouteLease) (PeerRouteBinding, error) {
	if control == nil {
		return PeerRouteBinding{}, ErrControlPlaneNotConfigured
	}
	identity, err := control.store.LocalIdentity()
	if err != nil {
		return PeerRouteBinding{}, err
	}
	if lease.ID == "" || lease.SourceNodeID != identity.NodeID || lease.TargetNodeID == identity.NodeID ||
		lease.Status != RouteLeaseActive || !lease.ExpiresAt.After(control.now()) || lease.Visibility != "entity" ||
		(lease.Protocol != "http" && lease.Protocol != "ws") || strings.TrimSpace(lease.Hostname) == "" {
		return PeerRouteBinding{}, errors.New("peer route lease is not locally bindable")
	}
	if _, err := control.NewPeerGatewayForwardPlanDigest(lease.ID, http.MethodGet, "/", sha256.Sum256(nil)); err != nil {
		return PeerRouteBinding{}, err
	}
	gateway.Stop(lease.ID)
	token, err := peerRouteToken()
	if err != nil {
		return PeerRouteBinding{}, err
	}
	references, err := gateway.supervisor.secretDelivery.IssueEnvironment(gateway.packageID, map[string]string{
		peerroute.CredentialEnvironment: token,
	})
	if err != nil {
		return PeerRouteBinding{}, fmt.Errorf("issue peer-route credential: %w", err)
	}
	input := peerroute.NewRequest(peerRouteRequestID(lease.ID, peerroute.OperationBind), peerroute.OperationBind, lease.ID)
	input.PocketID = lease.PocketID
	input.ItemID = firstNonEmpty(lease.FromService, lease.RouteKey)
	input.Hostname = lease.Hostname
	input.RouteProtocol = lease.Protocol
	input.SecretDeliveries = references
	invocation, err := gateway.invocation(input, pluginprotocol.OperationApply, []string{
		peerroute.Capability, peerroute.ListenCapability, string(hostprotocol.CapabilityNetworkListen), string(hostprotocol.CapabilityNetworkConnect),
	})
	if err != nil {
		return PeerRouteBinding{}, err
	}
	invocation.SecretRefs = []packageprotocol.SecretReference{{Name: secretdelivery.ReferenceName, Capability: secretdelivery.Capability}}
	if err := gateway.supervisor.peerRouteFacade.Bind(gateway.packageID, lease.ID, control, invocation); err != nil {
		return PeerRouteBinding{}, err
	}
	operationContext, cancelOperation := context.WithTimeout(context.Background(), peerRoutePackageCallWindow)
	defer cancelOperation()
	invocation, err = gateway.supervisor.enforceInvocationHostCapability(operationContext, invocation, hostprotocol.CapabilityNetworkListen, func(value *hostprotocol.EnforcementRequest) {
		value.Network = &hostprotocol.NetworkIntent{
			Operation: "listen", Protocol: "tcp", Host: "0.0.0.0", Port: 0, Scope: hostprotocol.NetworkScopePeerRoute,
		}
	})
	if err != nil {
		gateway.supervisor.peerRouteFacade.Unbind(gateway.packageID, lease.ID)
		return PeerRouteBinding{}, fmt.Errorf("authorize peer-route listener: %w", err)
	}
	response, err := gateway.invoke(operationContext, invocation, input)
	if err != nil {
		gateway.supervisor.peerRouteFacade.Unbind(gateway.packageID, lease.ID)
		return PeerRouteBinding{}, err
	}
	address := &url.URL{
		Scheme: "http", User: url.UserPassword("xallet", token),
		Host: lease.Hostname + ":" + strconv.Itoa(response.Port),
	}
	binding := PeerRouteBinding{LeaseID: lease.ID, Hostname: lease.Hostname, URL: address.String()}
	gateway.mu.Lock()
	gateway.routes[lease.ID] = packagePeerRouteBinding{binding: binding, pocketID: input.PocketID, itemID: input.ItemID}
	gateway.mu.Unlock()
	return binding, nil
}

func (gateway *packagePeerRouteGateway) Stop(leaseID string) {
	if gateway == nil {
		return
	}
	leaseID = strings.TrimSpace(leaseID)
	gateway.mu.Lock()
	route, found := gateway.routes[leaseID]
	delete(gateway.routes, leaseID)
	gateway.mu.Unlock()
	if !found {
		gateway.supervisor.peerRouteFacade.Unbind(gateway.packageID, leaseID)
		return
	}
	input := peerroute.NewRequest(peerRouteRequestID(leaseID, peerroute.OperationStop), peerroute.OperationStop, leaseID)
	invocation, err := gateway.invocationForScope(input, pluginprotocol.OperationRemove, route.pocketID, route.itemID, []string{peerroute.Capability})
	if err == nil {
		operationContext, cancelOperation := context.WithTimeout(context.Background(), peerRoutePackageCallWindow)
		_, _ = gateway.invoke(operationContext, invocation, input)
		cancelOperation()
	}
	gateway.supervisor.peerRouteFacade.Unbind(gateway.packageID, leaseID)
}

func (gateway *packagePeerRouteGateway) Close() {
	if gateway == nil {
		return
	}
	gateway.mu.Lock()
	routes := gateway.routes
	gateway.routes = map[string]packagePeerRouteBinding{}
	gateway.mu.Unlock()
	input := peerroute.NewRequest("peer-route:all:stop", peerroute.OperationStop, "")
	if invocation, err := gateway.invocationForScope(input, pluginprotocol.OperationRemove, "", "peer-route", []string{peerroute.Capability}); err == nil {
		operationContext, cancelOperation := context.WithTimeout(context.Background(), peerRoutePackageCallWindow)
		_, _ = gateway.invoke(operationContext, invocation, input)
		cancelOperation()
	}
	for leaseID := range routes {
		gateway.supervisor.peerRouteFacade.Unbind(gateway.packageID, leaseID)
	}
}

func (gateway *packagePeerRouteGateway) Prune(control *ControlPlane) {
	if gateway == nil || control == nil {
		return
	}
	identity, err := control.store.LocalIdentity()
	if err != nil {
		return
	}
	gateway.mu.Lock()
	leaseIDs := make([]string, 0, len(gateway.routes))
	for leaseID := range gateway.routes {
		leaseIDs = append(leaseIDs, leaseID)
	}
	gateway.mu.Unlock()
	for _, leaseID := range leaseIDs {
		lease, err := control.GetRouteLease(leaseID)
		if err != nil || lease.SourceNodeID != identity.NodeID || lease.Status != RouteLeaseActive || !lease.ExpiresAt.After(control.now()) {
			gateway.Stop(leaseID)
		}
	}
}

func (gateway *packagePeerRouteGateway) invocation(input peerroute.Request, operation string, capabilities []string) (PluginInvocation, error) {
	return gateway.invocationForScope(input, operation, input.PocketID, input.ItemID, capabilities)
}

func (gateway *packagePeerRouteGateway) invocationForScope(input peerroute.Request, operation, pocketID, itemID string, capabilities []string) (PluginInvocation, error) {
	if gateway == nil || gateway.plugin == nil || gateway.supervisor == nil {
		return PluginInvocation{}, ErrPeerRouteGatewayPackageUnavailable
	}
	payload, err := json.Marshal(input)
	if err != nil {
		return PluginInvocation{}, fmt.Errorf("encode peer-route request: %w", err)
	}
	invocation := PluginInvocation{
		Operation: operation, RequestID: input.RequestID, Kind: pluginprotocol.KindOrganizer,
		PackageID: gateway.packageID, NodeID: gateway.nodeID, PocketID: pocketID, ItemID: itemID,
		Load:   Manifest{ID: "peer-route:" + firstNonEmpty(input.LeaseID, "all"), ItemID: itemID, ServiceID: gateway.packageID},
		Driver: &Driver{Component: "peer-route-gateway"}, CapabilityContext: append([]string(nil), capabilities...), Intent: payload,
	}
	return admitPackageInvocation(invocation, gateway.plugin, packageprotocol.RoleOrganizer)
}

func (gateway *packagePeerRouteGateway) invoke(ctx context.Context, invocation PluginInvocation, input peerroute.Request) (peerroute.Response, error) {
	result, err := gateway.plugin.Invoke(ctx, invocation)
	if err != nil {
		return peerroute.Response{}, fmt.Errorf("invoke peer-route Organizer: %w", err)
	}
	var response peerroute.Response
	if err := json.Unmarshal(result.Payload, &response); err != nil {
		return peerroute.Response{}, errors.New("peer-route Organizer returned an invalid response")
	}
	if err := response.Validate(input); err != nil {
		return peerroute.Response{}, fmt.Errorf("peer-route Organizer response: %w", err)
	}
	if !response.OK {
		return peerroute.Response{}, errors.New("peer-route Organizer did not accept the request")
	}
	return response, nil
}

func peerRouteRequestID(leaseID, operation string) string {
	return "peer-route:" + strings.TrimSpace(leaseID) + ":" + operation
}

type unavailablePeerRouteGateway struct{}

func (unavailablePeerRouteGateway) Bind(*ControlPlane, RouteLease) (PeerRouteBinding, error) {
	return PeerRouteBinding{}, ErrPeerRouteGatewayPackageUnavailable
}
func (unavailablePeerRouteGateway) Stop(string)         {}
func (unavailablePeerRouteGateway) Close()              {}
func (unavailablePeerRouteGateway) Prune(*ControlPlane) {}

var _ PeerRouteGateway = (*packagePeerRouteGateway)(nil)
var _ PeerRouteGateway = unavailablePeerRouteGateway{}
