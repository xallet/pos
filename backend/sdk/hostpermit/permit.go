// Package hostpermit lets an independently built Package validate the exact
// short-lived Host decision attached by xalletd before performing a native
// operating-system action.
package hostpermit

import (
	"fmt"
	"time"

	hostprotocol "github.com/akive/xallet/backend/protocol/host"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

// Request reconstructs the identity-bound request whose permit a Package must
// validate. bindIntent must set exactly one intent matching capability.
func Request(request pluginprotocol.Request, capability hostprotocol.Capability, bindIntent func(*hostprotocol.EnforcementRequest)) (hostprotocol.EnforcementRequest, error) {
	if request.Authorization == nil {
		return hostprotocol.EnforcementRequest{}, fmt.Errorf("Host capability authorization is required")
	}
	authorization := *request.Authorization
	value := hostprotocol.EnforcementRequest{
		Protocol: hostprotocol.Version, RequestID: authorization.RequestID, Operation: hostprotocol.OperationEnforce,
		Capability: capability, PackageID: request.PackageID, NodeID: request.NodeID,
		WorkerID: request.WorkerID, ContainerID: request.ContainerID,
		PocketID: request.PocketID, ItemID: request.ItemID, LoadID: request.LoadID,
		Authorization: authorization,
	}
	if bindIntent != nil {
		bindIntent(&value)
	}
	if err := value.Validate(); err != nil {
		return hostprotocol.EnforcementRequest{}, err
	}
	return value, nil
}

// Validate finds and verifies the decision for capability. A Package must call
// this immediately before the native action, not merely when decoding intent.
func Validate(request pluginprotocol.Request, capability hostprotocol.Capability, bindIntent func(*hostprotocol.EnforcementRequest), now time.Time) error {
	wanted, err := Request(request, capability, bindIntent)
	if err != nil {
		return err
	}
	for _, decision := range request.HostDecisions {
		if decision.Capability != capability {
			continue
		}
		return hostprotocol.ValidateCapabilityPermit(decision, wanted, now)
	}
	return fmt.Errorf("Host capability permit %q is required", capability)
}
