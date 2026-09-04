package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	hostprotocol "github.com/akive/xallet/backend/protocol/host"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

const hostBrokerPackageID = "xallet.io/host-broker"

var ErrHostCapabilityBrokerUnavailable = errors.New("Host capability broker is unavailable")
var ErrHostCapabilityDenied = errors.New("Host capability was denied")

// workerHostCapabilities derives native capabilities from the selected
// Worker's declared Package permissions. The Pocket does not get to erase a
// Package's own native requirements.
func workerHostCapabilities(descriptor pluginprotocol.Descriptor, operation string) []string {
	if operation != pluginprotocol.OperationApply && operation != pluginprotocol.OperationUpdate {
		return nil
	}
	capabilities := make([]string, 0, len(descriptor.Permissions))
	for _, permission := range descriptor.Permissions {
		switch strings.ToLower(strings.TrimSpace(permission)) {
		case "process":
			capabilities = append(capabilities, string(hostprotocol.CapabilityProcessSpawn))
		}
	}
	return uniqueSortedStrings(capabilities)
}

// enforceWorkerHostCapabilities gives the selected Host broker the final
// identity-bound decision before the Worker Package can cross into a native
// operating-system action. Process capabilities include the bounded command
// intent that must be inspected and bound to the permit; environment values,
// policy databases, and credentials do not cross this boundary.
func (s *Supervisor) enforceWorkerHostCapabilities(
	ctx context.Context,
	load Manifest,
	driver *Driver,
	packageID string,
	authorization packageprotocol.AuthorizationContext,
	capabilities []string,
) ([]hostprotocol.EnforcementDecision, error) {
	var process *hostprotocol.ProcessIntent
	if driver != nil {
		intent := hostprotocol.ProcessIntent{
			Command: driver.Command, Args: append([]string(nil), driver.Args...), WorkDir: workerProcessWorkDir(s.root, driver),
		}
		process = &intent
	}
	return s.enforcePackageHostCapabilities(ctx, load, packageID, authorization, capabilities, process)
}

// enforcePackageHostCapabilities is the shared native boundary for any
// Package role. Workers and Manager activation Packages receive the same
// identity-bound permit model; the role does not weaken Host enforcement.
func (s *Supervisor) enforcePackageHostCapabilities(
	ctx context.Context,
	load Manifest,
	packageID string,
	authorization packageprotocol.AuthorizationContext,
	capabilities []string,
	process *hostprotocol.ProcessIntent,
) ([]hostprotocol.EnforcementDecision, error) {
	if len(capabilities) == 0 {
		return nil, nil
	}
	manifest, broker, found := s.resolveObservedPackage("host.capability.enforce", packageprotocol.RoleOrganizer, hostBrokerPackageID)
	if !found || broker == nil {
		s.recordHostCapabilityDecision(load, "", false, "host.broker.unavailable", ErrHostCapabilityBrokerUnavailable.Error())
		return nil, ErrHostCapabilityBrokerUnavailable
	}
	decisions := make([]hostprotocol.EnforcementDecision, 0, len(capabilities))
	for _, capability := range capabilities {
		request := hostprotocol.EnforcementRequest{
			Protocol: hostprotocol.Version, RequestID: authorization.RequestID, Operation: hostprotocol.OperationEnforce,
			Capability: hostprotocol.Capability(capability), PackageID: packageID, NodeID: authorization.NodeID,
			WorkerID: authorization.WorkerID, ContainerID: authorization.ContainerID,
			PocketID: authorization.PocketID, ItemID: authorization.ItemID, LoadID: load.ID,
			Authorization: authorization,
		}
		if capability == string(hostprotocol.CapabilityProcessSpawn) && process != nil {
			intent := *process
			intent.Args = append([]string(nil), process.Args...)
			request.Process = &intent
		}
		if err := request.Validate(); err != nil {
			s.recordHostCapabilityDecision(load, capability, false, "host.request.invalid", err.Error())
			return nil, fmt.Errorf("%w: %v", ErrHostCapabilityDenied, err)
		}
		decision, err := s.enforceHostCapabilityRequest(ctx, load, manifest, broker, request)
		if err != nil {
			return nil, err
		}
		decisions = append(decisions, decision)
	}
	return decisions, nil
}

// enforceInvocationHostCapability protects a native action performed by a
// non-Worker Package adapter. The invocation must already have passed kernel
// admission; this method adds the Host decision that the Package validates
// immediately before touching the operating system.
func (s *Supervisor) enforceInvocationHostCapability(
	ctx context.Context,
	invocation PluginInvocation,
	capability hostprotocol.Capability,
	bindIntent func(*hostprotocol.EnforcementRequest),
) (PluginInvocation, error) {
	if invocation.Authorization == nil {
		return PluginInvocation{}, fmt.Errorf("%w: Package invocation has no authorization context", ErrHostCapabilityDenied)
	}
	authorization := *invocation.Authorization
	request := hostprotocol.EnforcementRequest{
		Protocol: hostprotocol.Version, RequestID: authorization.RequestID, Operation: hostprotocol.OperationEnforce,
		Capability: capability, PackageID: invocation.PackageID, NodeID: invocation.NodeID,
		WorkerID: invocation.WorkerID, ContainerID: invocation.ContainerID,
		PocketID: invocation.PocketID, ItemID: firstNonEmpty(invocation.ItemID, invocation.Load.ItemID),
		LoadID: invocation.Load.ID, Authorization: authorization,
	}
	if bindIntent != nil {
		bindIntent(&request)
	}
	load := invocation.Load
	if err := request.Validate(); err != nil {
		s.recordHostCapabilityDecision(load, string(capability), false, "host.request.invalid", err.Error())
		return PluginInvocation{}, fmt.Errorf("%w: %v", ErrHostCapabilityDenied, err)
	}
	manifest, broker, found := s.resolveObservedPackage("host.capability.enforce", packageprotocol.RoleOrganizer, hostBrokerPackageID)
	if !found || broker == nil {
		s.recordHostCapabilityDecision(load, string(capability), false, "host.broker.unavailable", ErrHostCapabilityBrokerUnavailable.Error())
		return PluginInvocation{}, ErrHostCapabilityBrokerUnavailable
	}
	decision, err := s.enforceHostCapabilityRequest(ctx, load, manifest, broker, request)
	if err != nil {
		return PluginInvocation{}, err
	}
	invocation.HostDecisions = append(invocation.HostDecisions, decision)
	return invocation, nil
}

func (s *Supervisor) enforceHostCapabilityRequest(
	ctx context.Context,
	load Manifest,
	manifest PluginManifest,
	broker PluginInvoker,
	request hostprotocol.EnforcementRequest,
) (hostprotocol.EnforcementDecision, error) {
	capability := string(request.Capability)
	payload, err := json.Marshal(request)
	if err != nil {
		return hostprotocol.EnforcementDecision{}, err
	}
	invocation := PluginInvocation{
		Operation: pluginprotocol.OperationApply, Kind: pluginprotocol.KindOrganizer,
		PackageID: manifest.ID, TargetPackageID: request.PackageID, NodeID: request.NodeID,
		WorkerID: request.WorkerID, ContainerID: request.ContainerID,
		PocketID: request.PocketID, ItemID: request.ItemID,
		Load:              Manifest{ID: request.RequestID, ItemID: request.ItemID},
		CapabilityContext: []string{capability}, Intent: payload,
	}
	invocation, err = admitPackageInvocation(invocation, broker, packageprotocol.RoleOrganizer)
	if err != nil {
		s.recordHostCapabilityDecision(load, capability, false, "host.broker.admission_failed", err.Error())
		return hostprotocol.EnforcementDecision{}, fmt.Errorf("%w: %v", ErrHostCapabilityDenied, err)
	}
	result, err := broker.Invoke(ctx, invocation)
	if err != nil {
		s.recordHostCapabilityDecision(load, capability, false, "host.broker.failed", err.Error())
		return hostprotocol.EnforcementDecision{}, fmt.Errorf("%w: Host broker failed", ErrHostCapabilityDenied)
	}
	var decision hostprotocol.EnforcementDecision
	if err := json.Unmarshal(result.Payload, &decision); err != nil {
		s.recordHostCapabilityDecision(load, capability, false, "host.decision.invalid", "Host broker returned an invalid decision")
		return hostprotocol.EnforcementDecision{}, fmt.Errorf("%w: invalid Host broker decision", ErrHostCapabilityDenied)
	}
	if err := decision.Validate(request); err != nil {
		s.recordHostCapabilityDecision(load, capability, false, "host.decision.invalid", err.Error())
		return hostprotocol.EnforcementDecision{}, fmt.Errorf("%w: %v", ErrHostCapabilityDenied, err)
	}
	s.recordHostCapabilityDecision(load, capability, decision.Allowed, decision.Code, decision.Reason)
	if !decision.Allowed {
		return hostprotocol.EnforcementDecision{}, fmt.Errorf("%w: %s", ErrHostCapabilityDenied, decision.Reason)
	}
	return decision, nil
}

func workerProcessWorkDir(root string, driver *Driver) string {
	if driver == nil || strings.TrimSpace(driver.CWD) == "" {
		return root
	}
	return filepath.Join(root, driver.CWD)
}

func (s *Supervisor) recordHostCapabilityDecision(load Manifest, capability string, allowed bool, code, reason string) {
	if s == nil || s.store == nil {
		return
	}
	control := s.store.ControlPlane()
	if control == nil {
		return
	}
	entity, err := control.GetEntity()
	if err != nil {
		return
	}
	kind := "HOST_CAPABILITY_DENIED"
	if allowed {
		kind = "HOST_CAPABILITY_ALLOWED"
	}
	control.audit(entity.ID, kind, load.ID, map[string]any{
		"capability": capability, "allowed": allowed, "code": code, "reason": reason,
		"workerId": firstNonEmpty(load.WorkerID, s.store.WorkerIDForLoad(load.ID)),
	})
}
