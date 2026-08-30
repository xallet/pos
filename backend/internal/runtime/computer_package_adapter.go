package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	computerprotocol "github.com/akive/xallet/backend/protocol/computer"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

const computerObserverPackageID = "xallet.io/computer-observer"

// ObserveComputer asks the selected Computer Observer Organizer Package for
// placement-safe host facts. Native files, commands, and interface details
// remain inside that Package.
func (s *Supervisor) ObserveComputer(ctx context.Context, observedAt time.Time) (Computer, error) {
	if s == nil || s.plugins == nil {
		return Computer{}, fmt.Errorf("computer observer Package registry is unavailable")
	}
	s.computerPackageMu.RLock()
	observer := s.computerPackage
	packageID := s.computerPackageID
	s.computerPackageMu.RUnlock()
	if observer == nil {
		return Computer{}, fmt.Errorf("computer observer Package is not installed")
	}
	invoker, ok := observer.(PluginInvoker)
	if !ok {
		return Computer{}, fmt.Errorf("computer observer Package does not support observation")
	}
	identity, err := s.store.LocalIdentity()
	if err != nil {
		return Computer{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	request := computerprotocol.NewRequest("computer-environment-observation:" + observedAt.UTC().Format(time.RFC3339Nano))
	payload, err := json.Marshal(request)
	if err != nil {
		return Computer{}, fmt.Errorf("encode computer observation request: %w", err)
	}
	invocation := PluginInvocation{
		Operation: pluginprotocol.OperationObserve, Kind: pluginprotocol.KindOrganizer,
		PackageID: packageID, NodeID: identity.NodeID,
		Load:   Manifest{ID: request.RequestID, ItemID: packageID},
		Driver: &Driver{Component: "computer-observer"}, Intent: payload,
	}
	invocation, err = admitPackageInvocation(invocation, invoker, packageprotocol.RoleOrganizer)
	if err != nil {
		return Computer{}, err
	}
	result, err := invoker.Invoke(ctx, invocation)
	if err != nil {
		return Computer{}, err
	}
	if len(result.Payload) == 0 {
		return Computer{}, fmt.Errorf("computer observer returned an empty response")
	}
	var response computerprotocol.Response
	if err := json.Unmarshal(result.Payload, &response); err != nil {
		return Computer{}, fmt.Errorf("decode computer observation response: %w", err)
	}
	if response.Protocol != computerprotocol.Version || response.RequestID != request.RequestID {
		return Computer{}, fmt.Errorf("computer observation response identity does not match request")
	}
	if !response.OK {
		return Computer{}, fmt.Errorf("computer observer Package failed: %s", firstNonEmpty(response.Error, "observation failed"))
	}
	if strings.TrimSpace(response.Schema) == "" {
		response.Schema = computerSchema
	}
	if response.ObservedAt.IsZero() {
		response.ObservedAt = observedAt
	}
	return Computer{
		Schema: response.Schema, Platform: response.Platform, Architecture: response.Architecture,
		Runtime: response.Runtime, CPUCount: response.CPUCount, CPUCapacity: response.CPUCapacity,
		MemoryCapacityBytes: response.MemoryCapacityBytes, Containerized: response.Containerized,
		Network:    ComputerNetwork{InterfaceCount: response.Network.InterfaceCount, Online: response.Network.Online, PrivateNetwork: response.Network.PrivateNetwork},
		ObservedAt: response.ObservedAt,
	}, nil
}
