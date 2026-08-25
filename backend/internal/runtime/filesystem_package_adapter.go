package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	filesystemprotocol "github.com/akive/xallet/backend/protocol/filesystem"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	"github.com/akive/xallet/backend/sdk/filesystemprobe"
)

const filesystemObserverPackageID = "xallet.io/filesystem-observer"

func (s *Supervisor) observeFilesystemUsage(ctx context.Context, path string) (int64, bool) {
	s.reconcileMu.Lock()
	packageObserver := s.filesystemPackage
	packageID := s.filesystemPackageID
	allowFallback := s.allowFilesystemFallback.Load()
	s.reconcileMu.Unlock()
	if packageObserver != nil {
		identity, err := s.store.LocalIdentity()
		if err != nil {
			return 0, false
		}
		request := filesystemprotocol.NewRequest("filesystem:usage:"+strings.TrimSpace(path), path)
		payload, err := json.Marshal(request)
		if err != nil {
			return 0, false
		}
		if strings.TrimSpace(packageID) == "" {
			packageID = packageObserver.ID()
		}
		invocation := PluginInvocation{
			Operation: pluginprotocol.OperationObserve, Kind: pluginprotocol.KindOrganizer,
			PackageID: packageID, NodeID: identity.NodeID,
			Load:   Manifest{ID: request.RequestID, ItemID: packageID},
			Driver: &Driver{Component: "filesystem-observer"}, Intent: payload,
		}
		invocation, err = admitPackageInvocation(invocation, packageObserver, packageprotocol.RoleOrganizer)
		if err != nil {
			return 0, false
		}
		result, err := packageObserver.Invoke(ctx, invocation)
		if err != nil || len(result.Payload) == 0 {
			return 0, false
		}
		var response filesystemprotocol.Response
		if err := json.Unmarshal(result.Payload, &response); err != nil || response.Protocol != filesystemprotocol.Version || response.RequestID != request.RequestID || !response.OK {
			return 0, false
		}
		return response.UsedBytes, response.Available
	}
	if !allowFallback {
		return 0, false
	}
	return filesystemprobe.DirectoryUsageBytes(path)
}

// ObserveFilesystemUsage exposes the selected filesystem Organizer seam to
// host inventory and tests without exposing the Package implementation.
func (s *Supervisor) ObserveFilesystemUsage(ctx context.Context, path string) (int64, bool, error) {
	if s == nil {
		return 0, false, errors.New("filesystem Organizer is unavailable")
	}
	used, available := s.observeFilesystemUsage(ctx, path)
	if !available {
		return 0, false, fmt.Errorf("filesystem usage is unavailable")
	}
	return used, true, nil
}
