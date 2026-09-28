package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	packageprotocol "github.com/xallet/xallet/protocol"
	hostprotocol "github.com/xallet/xallet/protocol/host"
	networkprotocol "github.com/xallet/xallet/protocol/network"
	pluginprotocol "github.com/xallet/xallet/protocol/plugin"
	"github.com/xallet/xallet/sdk/networktarget"
)

const networkObserverPackageID = "xallet.io/network-observer"

type NetworkProbeAdapter interface {
	ProbeURL(context.Context, string, Manifest) HealthProbeResult
	ProbeTCP(context.Context, string, Manifest) HealthProbeResult
}

type packageNetworkProbe struct {
	plugin     PluginInvoker
	packageID  string
	nodeID     string
	supervisor *Supervisor
}

func newPackageNetworkProbe(plugin PluginInvoker, packageID, nodeID string, supervisor *Supervisor) NetworkProbeAdapter {
	if plugin == nil || strings.TrimSpace(packageID) == "" {
		return nil
	}
	return &packageNetworkProbe{plugin: plugin, packageID: packageID, nodeID: strings.TrimSpace(nodeID), supervisor: supervisor}
}

func (a *packageNetworkProbe) ProbeURL(ctx context.Context, targetURL string, load Manifest) HealthProbeResult {
	requestID := "health:network:" + firstNonEmpty(load.ID, a.packageID)
	request := networkprotocol.NewRequest(requestID, targetURL)
	return a.probe(ctx, request, load)
}

func (a *packageNetworkProbe) ProbeTCP(ctx context.Context, address string, load Manifest) HealthProbeResult {
	requestID := "health:tcp:" + firstNonEmpty(load.ID, a.packageID)
	request := networkprotocol.NewTCPRequest(requestID, address)
	return a.probe(ctx, request, load)
}

func (a *packageNetworkProbe) probe(ctx context.Context, request networkprotocol.Request, load Manifest) HealthProbeResult {
	if err := request.Validate(); err != nil {
		return HealthProbeResult{Configured: true, Healthy: false, Message: "network health probe destination is invalid"}
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return HealthProbeResult{Configured: true, Healthy: false, Message: "network health probe could not be encoded"}
	}
	loadID := strings.TrimSpace(load.ID)
	if loadID == "" {
		loadID = request.RequestID
	}
	itemID := firstNonEmpty(strings.TrimSpace(load.ItemID), a.packageID)
	invocation := PluginInvocation{
		Operation: pluginprotocol.OperationObserve, Kind: pluginprotocol.KindOrganizer,
		PackageID: a.packageID, NodeID: a.nodeID, PocketID: strings.TrimSpace(load.ApplicationID), ItemID: itemID,
		Load: Manifest{
			ID: loadID, ServiceID: strings.TrimSpace(load.ServiceID), ApplicationID: strings.TrimSpace(load.ApplicationID), ItemID: itemID,
		},
		Driver: &Driver{Component: "network-observer"}, Intent: payload,
		CapabilityContext: []string{string(hostprotocol.CapabilityNetworkConnect)},
	}
	invocation, err = admitPackageInvocation(invocation, a.plugin, packageprotocol.RoleOrganizer)
	if err != nil {
		return HealthProbeResult{Configured: true, Healthy: false, Message: "network Organizer Package admission failed"}
	}
	if a.supervisor == nil {
		return HealthProbeResult{Configured: true, Healthy: false, Message: "Host capability broker is unavailable"}
	}
	destination, err := networkHostIntent(request)
	if err != nil {
		return HealthProbeResult{Configured: true, Healthy: false, Message: "network health probe destination is invalid"}
	}
	invocation, err = a.supervisor.enforceInvocationHostCapability(ctx, invocation, hostprotocol.CapabilityNetworkConnect, func(value *hostprotocol.EnforcementRequest) {
		value.Network = &destination
	})
	if err != nil {
		return HealthProbeResult{Configured: true, Healthy: false, Message: "network health probe was denied by Host policy: " + err.Error()}
	}
	result, err := a.plugin.Invoke(ctx, invocation)
	if err != nil {
		return HealthProbeResult{Configured: true, Healthy: false, Message: "network Organizer Package probe failed"}
	}
	if len(result.Payload) == 0 {
		return HealthProbeResult{Configured: true, Healthy: false, Message: "network Organizer Package returned no probe result"}
	}
	var response networkprotocol.Response
	if err := json.Unmarshal(result.Payload, &response); err != nil {
		return HealthProbeResult{Configured: true, Healthy: false, Message: "network Organizer Package returned an invalid probe result"}
	}
	if response.Protocol != networkprotocol.Version || response.RequestID != request.RequestID {
		return HealthProbeResult{Configured: true, Healthy: false, Message: "network Organizer Package returned a mismatched probe result"}
	}
	if !response.OK {
		return HealthProbeResult{Configured: true, Healthy: false, Message: "network Organizer Package probe failed"}
	}
	message := response.Message
	if message == "" && request.Operation == networkprotocol.OperationProbeTCP {
		message = map[bool]string{true: "TCP health probe passed", false: "TCP health probe failed"}[response.Healthy]
	}
	return HealthProbeResult{Configured: true, Healthy: response.Healthy, Message: firstNonEmpty(message, networkProbeMessage(response.Healthy, response.StatusCode))}
}

func networkHostIntent(request networkprotocol.Request) (hostprotocol.NetworkIntent, error) {
	switch request.Operation {
	case networkprotocol.OperationProbe:
		return networktarget.ConnectIntent(request.URL)
	case networkprotocol.OperationProbeTCP:
		return networktarget.TCPConnectIntent(request.Address)
	default:
		return hostprotocol.NetworkIntent{}, fmt.Errorf("unsupported network observation %q", request.Operation)
	}
}

func networkProbeMessage(healthy bool, statusCode int) string {
	if healthy {
		return "HTTP health probe passed"
	}
	if statusCode > 0 {
		return "HTTP health probe returned " + strconv.Itoa(statusCode)
	}
	return "HTTP health probe failed"
}

var _ NetworkProbeAdapter = (*packageNetworkProbe)(nil)
