package runtime

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	networkprotocol "github.com/akive/xallet/backend/protocol/network"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

const networkObserverPackageID = "xallet.io/network-observer"

type NetworkProbeAdapter interface {
	ProbeURL(context.Context, string, Manifest) HealthProbeResult
}

type packageNetworkProbe struct {
	plugin    PluginInvoker
	packageID string
}

func newPackageNetworkProbe(plugin PluginInvoker, packageID string) NetworkProbeAdapter {
	if plugin == nil || strings.TrimSpace(packageID) == "" {
		return nil
	}
	return &packageNetworkProbe{plugin: plugin, packageID: packageID}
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
		PackageID: a.packageID, Load: Manifest{ID: requestID, ItemID: a.packageID},
		Driver: &Driver{Component: "network-observer"}, Intent: payload,
	}
	invocation, err = admitPackageInvocation(invocation, a.plugin, packageprotocol.RoleOrganizer)
	if err != nil {
		return HealthProbeResult{Configured: true, Healthy: false, Message: "network Organizer Package admission failed"}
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
