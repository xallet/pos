package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	filesystemprotocol "github.com/akive/xallet/backend/protocol/filesystem"
	hostprotocol "github.com/akive/xallet/backend/protocol/host"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

const filesystemVolumePackageID = "xallet.io/filesystem-organizer"

type packageFilesystemVolumeAdapter struct {
	plugin     PluginInvoker
	packageID  string
	nodeID     string
	supervisor *Supervisor
}

func newPackageFilesystemVolumeAdapter(plugin PluginInvoker, packageID, nodeID string, supervisor *Supervisor) *packageFilesystemVolumeAdapter {
	if plugin == nil || strings.TrimSpace(packageID) == "" {
		return nil
	}
	return &packageFilesystemVolumeAdapter{plugin: plugin, packageID: packageID, nodeID: strings.TrimSpace(nodeID), supervisor: supervisor}
}

func (a *packageFilesystemVolumeAdapter) EnsureVolume(ctx context.Context, path string, labels map[string]string) error {
	request := filesystemprotocol.NewEnsureVolumeRequest("filesystem-volume:ensure", path, labels)
	_, err := a.invoke(ctx, pluginprotocol.OperationApply, request)
	return err
}

func (a *packageFilesystemVolumeAdapter) RemoveVolume(ctx context.Context, path string) error {
	request := filesystemprotocol.NewRemoveVolumeRequest("filesystem-volume:remove", path)
	_, err := a.invoke(ctx, pluginprotocol.OperationRemove, request)
	return err
}

func (a *packageFilesystemVolumeAdapter) invoke(ctx context.Context, operation string, request filesystemprotocol.Request) (filesystemprotocol.Response, error) {
	payload, err := json.Marshal(request)
	if err != nil {
		return filesystemprotocol.Response{}, fmt.Errorf("encode filesystem volume Organizer request: %w", err)
	}
	invocation := PluginInvocation{
		Operation: operation, Kind: pluginprotocol.KindOrganizer, PackageID: a.packageID, NodeID: a.nodeID,
		Load:   Manifest{ID: request.RequestID, ItemID: a.packageID},
		Driver: &Driver{Component: "filesystem-organizer"}, Intent: payload,
		CapabilityContext: []string{string(hostprotocol.CapabilityFilesystemWrite)},
	}
	invocation, err = admitPackageInvocation(invocation, a.plugin, packageprotocol.RoleOrganizer)
	if err != nil {
		return filesystemprotocol.Response{}, err
	}
	if a.supervisor == nil {
		return filesystemprotocol.Response{}, ErrHostCapabilityBrokerUnavailable
	}
	nativeOperation := "create"
	if request.Operation == filesystemprotocol.OperationRemoveVolume {
		nativeOperation = "remove"
	}
	invocation, err = a.supervisor.enforceInvocationHostCapability(ctx, invocation, hostprotocol.CapabilityFilesystemWrite, func(value *hostprotocol.EnforcementRequest) {
		value.Filesystem = &hostprotocol.FilesystemIntent{Operation: nativeOperation, Path: request.Path, Recursive: true}
	})
	if err != nil {
		return filesystemprotocol.Response{}, err
	}
	result, err := a.plugin.Invoke(ctx, invocation)
	if err != nil {
		return filesystemprotocol.Response{}, err
	}
	if len(result.Payload) == 0 {
		return filesystemprotocol.Response{}, errors.New("filesystem volume Organizer returned an empty response")
	}
	var response filesystemprotocol.Response
	if err := json.Unmarshal(result.Payload, &response); err != nil {
		return filesystemprotocol.Response{}, fmt.Errorf("decode filesystem volume Organizer response: %w", err)
	}
	if response.Protocol != filesystemprotocol.Version || response.RequestID != request.RequestID {
		return filesystemprotocol.Response{}, errors.New("filesystem volume Organizer response identity does not match request")
	}
	if !response.OK {
		return response, errors.New("filesystem volume Organizer operation failed")
	}
	return response, nil
}
