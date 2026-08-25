package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	processprotocol "github.com/akive/xallet/backend/protocol/process"
)

const processObserverPackageID = "xallet.io/process-observer"

// ObserveComputerProcesses asks the selected Organizer Package for the
// privacy-safe process summary used by Computer inventory. Native commands
// and raw process records stay inside the Package boundary.
func (s *Supervisor) ObserveComputerProcesses(ctx context.Context, observedAt time.Time) (ComputerProcessObservation, error) {
	if s == nil || s.plugins == nil {
		return ComputerProcessObservation{}, fmt.Errorf("process observer Package registry is unavailable")
	}
	manifest, invoker, ok := s.resolveObservedPackage("computer.processes", packageprotocol.RoleOrganizer, processObserverPackageID)
	if !ok {
		return ComputerProcessObservation{}, fmt.Errorf("process observer Package is not installed")
	}
	packageID := manifest.ID
	identity, err := s.store.LocalIdentity()
	if err != nil {
		return ComputerProcessObservation{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	request := processprotocol.NewRequest("computer-process-observation:" + observedAt.UTC().Format(time.RFC3339Nano))
	payload, err := json.Marshal(request)
	if err != nil {
		return ComputerProcessObservation{}, fmt.Errorf("encode process observation request: %w", err)
	}
	invocation := PluginInvocation{
		Operation: pluginprotocol.OperationObserve,
		Kind:      pluginprotocol.KindOrganizer,
		PackageID: packageID,
		NodeID:    identity.NodeID,
		Load:      Manifest{ID: request.RequestID, ItemID: packageID},
		Driver:    &Driver{Component: "process-observer"},
		Intent:    payload,
	}
	invocation, err = admitPackageInvocation(invocation, invoker, packageprotocol.RoleOrganizer)
	if err != nil {
		return ComputerProcessObservation{}, err
	}
	result, err := invoker.Invoke(ctx, invocation)
	if err != nil {
		return ComputerProcessObservation{}, err
	}
	if len(result.Payload) == 0 {
		return ComputerProcessObservation{}, fmt.Errorf("process observer returned an empty response")
	}
	var response processprotocol.Response
	if err := json.Unmarshal(result.Payload, &response); err != nil {
		return ComputerProcessObservation{}, fmt.Errorf("decode process observation response: %w", err)
	}
	if response.Protocol != processprotocol.Version || response.RequestID != request.RequestID {
		return ComputerProcessObservation{}, fmt.Errorf("process observation response identity does not match request")
	}
	if !response.OK {
		return ComputerProcessObservation{}, fmt.Errorf("process observer Package failed: %s", firstNonEmpty(response.Error, "observation failed"))
	}
	status := strings.TrimSpace(response.Status)
	if status == "" {
		status = "unavailable"
	}
	return ComputerProcessObservation{Status: status, Count: response.Count, ObservedAt: observedAt}, nil
}
