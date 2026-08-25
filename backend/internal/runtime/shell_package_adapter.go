package runtime

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	shellprotocol "github.com/akive/xallet/backend/protocol/shell"
)

const shellOrganizerPackageID = "xallet.io/shell-organizer"

type ShellProbeAdapter interface {
	ProbeCommand(context.Context, string, Manifest, *Driver, string, []string) HealthProbeResult
}

type packageShellProbe struct {
	plugin    PluginInvoker
	packageID string
}

func newPackageShellProbe(plugin PluginInvoker, packageID string) ShellProbeAdapter {
	if plugin == nil || strings.TrimSpace(packageID) == "" {
		return nil
	}
	return &packageShellProbe{plugin: plugin, packageID: packageID}
}

func (a *packageShellProbe) ProbeCommand(
	ctx context.Context,
	root string,
	load Manifest,
	driver *Driver,
	command string,
	args []string,
) HealthProbeResult {
	directory := root
	if driver != nil && strings.TrimSpace(driver.CWD) != "" {
		directory = filepath.Join(root, driver.CWD)
	}
	requestID := "health:shell:" + firstNonEmpty(load.ID, a.packageID)
	request := shellprotocol.NewRequest(requestID, directory, command, args...)
	payload, err := json.Marshal(request)
	if err != nil {
		return HealthProbeResult{Configured: true, Healthy: false, Message: "shell health probe could not be encoded"}
	}
	invocationDriver := driver
	if invocationDriver == nil {
		invocationDriver = &Driver{}
	}
	invocation := PluginInvocation{
		Operation:         pluginprotocol.OperationObserve,
		Kind:              pluginprotocol.KindOrganizer,
		PackageID:         a.packageID,
		Load:              Manifest{ID: requestID, ItemID: a.packageID},
		Driver:            invocationDriver,
		Intent:            payload,
		SecretEnvironment: cloneStringMap(invocationDriver.Environment),
	}
	invocation, err = admitPackageInvocation(invocation, a.plugin, packageprotocol.RoleOrganizer)
	if err != nil {
		return HealthProbeResult{Configured: true, Healthy: false, Message: "shell Organizer Package admission failed"}
	}
	result, err := a.plugin.Invoke(ctx, invocation)
	if err != nil {
		return HealthProbeResult{Configured: true, Healthy: false, Message: "shell Organizer Package probe failed"}
	}
	if len(result.Payload) == 0 {
		return HealthProbeResult{Configured: true, Healthy: false, Message: "shell Organizer Package returned no probe result"}
	}
	var response shellprotocol.Response
	if err := json.Unmarshal(result.Payload, &response); err != nil {
		return HealthProbeResult{Configured: true, Healthy: false, Message: "shell Organizer Package returned an invalid probe result"}
	}
	if response.Protocol != shellprotocol.Version || response.RequestID != request.RequestID {
		return HealthProbeResult{Configured: true, Healthy: false, Message: "shell Organizer Package returned a mismatched probe result"}
	}
	if !response.OK {
		return HealthProbeResult{Configured: true, Healthy: false, Message: "shell Organizer Package probe failed"}
	}
	return HealthProbeResult{Configured: true, Healthy: response.Healthy, Message: firstNonEmpty(response.Message, shellProbeMessage(response.Healthy))}
}

func shellProbeMessage(healthy bool) string {
	if healthy {
		return "command health probe passed"
	}
	return "command health probe failed"
}

var _ ShellProbeAdapter = (*packageShellProbe)(nil)
