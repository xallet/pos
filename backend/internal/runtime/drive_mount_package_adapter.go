package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	driveprotocol "github.com/akive/xallet/backend/protocol/drive"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

const driveMountPackageID = "xallet.io/drive-mounter"

type packageDriveMountAdapter struct {
	plugin    PluginInvoker
	packageID string
}

func newPackageDriveMountAdapter(plugin PluginInvoker, packageID string) *packageDriveMountAdapter {
	if plugin == nil || strings.TrimSpace(packageID) == "" {
		return nil
	}
	return &packageDriveMountAdapter{plugin: plugin, packageID: packageID}
}

func (a *packageDriveMountAdapter) Mount(ctx context.Context, nodeID string, spec DriveMountSpec, grantID string) (driveprotocol.Response, error) {
	request := driveprotocol.NewMountRequest(
		"drive-mount:"+spec.DiskID, spec.DiskID, spec.Drive.ID, spec.Drive.Provider,
		spec.Drive.RootFolder, spec.MountPoint, spec.Drive.SecretRef,
	)
	return a.invoke(ctx, nodeID, pluginprotocol.OperationApply, request, grantID)
}

func (a *packageDriveMountAdapter) Unmount(ctx context.Context, nodeID string, spec DriveMountSpec, grantID string) (driveprotocol.Response, error) {
	request := driveprotocol.NewUnmountRequest(
		"drive-unmount:"+spec.DiskID, spec.DiskID, spec.Drive.ID, spec.Drive.Provider,
		spec.Drive.RootFolder, spec.MountPoint, spec.Drive.SecretRef,
	)
	return a.invoke(ctx, nodeID, pluginprotocol.OperationRemove, request, grantID)
}

func (a *packageDriveMountAdapter) invoke(ctx context.Context, nodeID, operation string, request driveprotocol.Request, grantID string) (driveprotocol.Response, error) {
	payload, err := json.Marshal(request)
	if err != nil {
		return driveprotocol.Response{}, fmt.Errorf("encode drive Organizer request: %w", err)
	}
	invocation := PluginInvocation{
		Operation: operation, Kind: pluginprotocol.KindOrganizer, PackageID: a.packageID, NodeID: nodeID,
		ApprovalID: grantID, Load: Manifest{ID: request.RequestID, ItemID: request.DiskID},
		Driver: &Driver{Provider: request.Provider, Component: "drive-mounter"}, Intent: payload,
	}
	invocation, err = admitPackageInvocation(invocation, a.plugin, packageprotocol.RoleOrganizer)
	if err != nil {
		return driveprotocol.Response{}, err
	}
	result, err := a.plugin.Invoke(ctx, invocation)
	if err != nil {
		return driveprotocol.Response{}, err
	}
	if len(result.Payload) == 0 {
		return driveprotocol.Response{}, errors.New("drive Organizer returned an empty response")
	}
	var response driveprotocol.Response
	if err := json.Unmarshal(result.Payload, &response); err != nil {
		return driveprotocol.Response{}, fmt.Errorf("decode drive Organizer response: %w", err)
	}
	if response.Protocol != driveprotocol.Version || response.RequestID != request.RequestID {
		return driveprotocol.Response{}, errors.New("drive Organizer response identity does not match request")
	}
	if !response.OK {
		return response, errors.New("drive Organizer operation failed")
	}
	return response, nil
}
