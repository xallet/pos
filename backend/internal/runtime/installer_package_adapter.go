package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	installerprotocol "github.com/akive/xallet/backend/protocol/installer"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

// packageInstallerAdapter translates the existing PackageAdapter seam into
// the selected installer Manager Package. It contains no native installer
// command construction.
type packageInstallerAdapter struct {
	plugin    PluginInvoker
	packageID string
	managerID string
}

func newPackageInstallerAdapter(plugin PluginInvoker, packageID string) PackageAdapter {
	if plugin == nil || strings.TrimSpace(packageID) == "" {
		return nil
	}
	return &packageInstallerAdapter{plugin: plugin, packageID: packageID}
}

func newScopedPackageInstallerAdapter(plugin PluginInvoker, packageID, managerID string) PackageAdapter {
	adapter := newPackageInstallerAdapter(plugin, packageID)
	if typed, ok := adapter.(*packageInstallerAdapter); ok {
		typed.managerID = packageManagerRouteKey(managerID)
	}
	return adapter
}

func (a *packageInstallerAdapter) Verify(ctx context.Context, managerID, packageName, binary string) (bool, error) {
	managerID = firstNonEmpty(a.managerID, managerID)
	request := installerprotocol.NewRequest("verify:"+managerID+":"+packageName, installerprotocol.OperationVerify)
	request.Manager, request.Package, request.Binary = managerID, packageName, binary
	response, err := a.invoke(ctx, pluginprotocol.OperationObserve, request)
	if err != nil {
		return false, err
	}
	return response.Installed, nil
}

func (a *packageInstallerAdapter) Install(ctx context.Context, managerID string, pkg PocketPackage) error {
	managerID = firstNonEmpty(a.managerID, managerID)
	request := installerprotocol.NewRequest("install:"+managerID+":"+pkg.Name, installerprotocol.OperationInstall)
	request.Manager, request.Package, request.Binary = managerID, pkg.Name, pkg.Binary
	if pkg.Install != nil {
		request.Command, request.Args = pkg.Install.Command, append([]string(nil), pkg.Install.Args...)
	}
	_, err := a.invoke(ctx, pluginprotocol.OperationApply, request)
	return err
}

func (a *packageInstallerAdapter) BuilderRecipes(ctx context.Context, capability string) ([]installerprotocol.BuilderRecipe, error) {
	request := installerprotocol.NewRequest("catalog:"+capability, installerprotocol.OperationCatalog)
	request.Manager, request.Capability = a.managerID, capability
	response, err := a.invoke(ctx, pluginprotocol.OperationObserve, request)
	if err != nil {
		return nil, err
	}
	return append([]installerprotocol.BuilderRecipe(nil), response.Recipes...), nil
}

func (a *packageInstallerAdapter) invoke(ctx context.Context, operation string, request installerprotocol.Request) (installerprotocol.Response, error) {
	payload, err := json.Marshal(request)
	if err != nil {
		return installerprotocol.Response{}, fmt.Errorf("encode installer Manager request: %w", err)
	}
	invocation := PluginInvocation{
		Operation: operation,
		Kind:      pluginprotocol.KindManager,
		PackageID: a.packageID,
		Load:      Manifest{ID: "installer-manager:" + request.RequestID},
		Driver:    &Driver{Provider: request.Manager, Component: "installer-manager"},
		Intent:    payload,
	}
	invocation, err = admitPackageInvocation(invocation, a.plugin, packageprotocol.RoleManager)
	if err != nil {
		return installerprotocol.Response{}, err
	}
	result, err := a.plugin.Invoke(ctx, invocation)
	if err != nil {
		return installerprotocol.Response{}, err
	}
	if len(result.Payload) == 0 {
		return installerprotocol.Response{}, fmt.Errorf("installer Manager returned an empty response")
	}
	var response installerprotocol.Response
	if err := json.Unmarshal(result.Payload, &response); err != nil {
		return installerprotocol.Response{}, fmt.Errorf("decode installer Manager response: %w", err)
	}
	if response.Protocol != installerprotocol.Version || response.RequestID != request.RequestID {
		return installerprotocol.Response{}, fmt.Errorf("installer Manager response identity does not match request")
	}
	if !response.OK {
		return response, fmt.Errorf("installer Manager failed: %s", response.Error)
	}
	return response, nil
}
