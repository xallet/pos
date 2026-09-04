package runtime

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	hostprotocol "github.com/akive/xallet/backend/protocol/host"
	networkprotocol "github.com/akive/xallet/backend/protocol/network"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

const networkObserverPackageID = "xallet.io/network-observer"

type NetworkProbeAdapter interface {
	ProbeURL(context.Context, string, Manifest) HealthProbeResult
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
	payload, err := json.Marshal(request)
	if err != nil {
		return HealthProbeResult{Configured: true, Healthy: false, Message: "network health probe could not be encoded"}
	}
	invocation := PluginInvocation{
		Operation: pluginprotocol.OperationObserve, Kind: pluginprotocol.KindOrganizer,
		PackageID: a.packageID, NodeID: a.nodeID, Load: Manifest{ID: requestID, ItemID: a.packageID},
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
	destination, err := networkHostIntent(targetURL)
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
	return HealthProbeResult{Configured: true, Healthy: response.Healthy, Message: firstNonEmpty(response.Message, networkProbeMessage(response.Healthy, response.StatusCode))}
}

func networkHostIntent(targetURL string) (hostprotocol.NetworkIntent, error) {
	parsed, err := url.Parse(strings.TrimSpace(targetURL))
	if err != nil {
		return hostprotocol.NetworkIntent{}, err
	}
	port := 80
	if parsed.Scheme == "https" {
		port = 443
	}
	if parsed.Port() != "" {
		port, err = strconv.Atoi(parsed.Port())
		if err != nil {
			return hostprotocol.NetworkIntent{}, err
		}
	}
	intent := hostprotocol.NetworkIntent{Operation: "connect", Protocol: parsed.Scheme, Host: parsed.Hostname(), Port: port}
	return intent, intent.Validate()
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
