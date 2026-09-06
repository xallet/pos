package runtime

import (
	"fmt"
	"strings"

	packagekernel "github.com/akive/xallet/backend/kernel"
	packageprotocol "github.com/akive/xallet/backend/protocol"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

// recordExecutionAdmission keeps the kernel's safe Package/Node decision
// visible in the control-plane audit without copying provider-native intent.
func (s *Supervisor) recordExecutionAdmission(prefix, loadID, operation, capability string, admission packagekernel.ExecutionAdmission) {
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
	kind := prefix + "_EXECUTION_ADMITTED"
	if admission.Resolution.Status != packagekernel.ResolutionResolved {
		kind = prefix + "_EXECUTION_BLOCKED"
	} else if !admission.Allowed {
		kind = prefix + "_EXECUTION_PENDING"
	}
	control.audit(entity.ID, kind, loadID, map[string]any{
		"operation": operation, "capability": capability, "allowed": admission.Allowed,
		"resolution": admission.Resolution,
	})
}

func packageResolutionCandidate(pkg Plugin, packageID, nodeID, operation string, role packageprotocol.Role) packagekernel.ResolutionCandidate {
	descriptor := pkg.Descriptor()
	capabilities := append([]string(nil), descriptor.Capabilities...)
	capabilities = append(capabilities, descriptor.Provides...)
	// Transport operations and Package-provided capabilities are distinct
	// namespaces. Admission proves the concrete Package operation here; the
	// workload's requested capabilities remain in CapabilityContext.
	capabilities = append(capabilities, string(role)+"."+strings.TrimSpace(operation))
	status, health, trust := "available", "healthy", "local"
	if lifecycle, ok := pkg.(PluginLifecycle); ok {
		state := lifecycle.LifecycleState()
		if state.Status != "" {
			status = string(state.Status)
		}
		if strings.TrimSpace(state.Health) != "" {
			health = state.Health
		}
	}
	return packagekernel.ResolutionCandidate{
		PackageID: packageID, PackageRoles: []packageprotocol.Role{role}, NodeID: nodeID,
		Capabilities: uniqueSortedStrings(capabilities), Status: status, Health: health, Trust: trust,
	}
}

// admitPackageInvocation applies the kernel's neutral Package/Node resolution
// and authorization gate to adapter calls that do not pass through the
// Worker- or Pocket-Organizer reconciler. Provider adapters remain small: they
// translate their typed protocol, while the kernel binds the invocation to the
// selected Package before it crosses IPC/RPC.
func admitPackageInvocation(invocation PluginInvocation, pkg Plugin, role packageprotocol.Role) (PluginInvocation, error) {
	if pkg == nil {
		return PluginInvocation{}, fmt.Errorf("Package invocation requires a selected Package")
	}
	operation := strings.TrimSpace(invocation.Operation)
	if operation == "" || operation == pluginprotocol.OperationHandshake {
		return invocation, nil
	}
	packageID := firstNonEmpty(invocation.PackageID, pkg.ID())
	requestID := firstNonEmpty(invocation.Load.ID, invocation.PocketID, packageID+":"+operation)
	capability := string(role) + "." + operation
	decision := packageprotocol.AuthorizationDecisionRecord{
		Protocol:  packageprotocol.AuthorizationProtocolVersion,
		RequestID: requestID,
		Decision:  packageprotocol.AuthorizationNotRequired,
		Reason:    "Package adapter operation is admitted by the kernel",
	}
	if invocation.Authorization != nil {
		decision.Decision = invocation.Authorization.Decision
		decision.GrantID = invocation.Authorization.GrantID
		decision.ApprovalID = invocation.Authorization.ApprovalID
		decision.Reason = invocation.Authorization.Reason
		decision.ExpiresAt = invocation.Authorization.ExpiresAt
	}
	admission, err := packagekernel.AdmitExecution(
		packagekernel.ExecutionAdmissionRequest{
			ID: requestID, Capability: capability, Action: operation,
			PackageID: packageID, NodeID: invocation.NodeID,
			WorkerID: invocation.WorkerID, BuilderPackageID: invocation.BuilderPackageID, ContainerID: invocation.ContainerID,
			PocketID: invocation.PocketID, ItemID: firstNonEmpty(invocation.ItemID, invocation.Load.ItemID),
			ApprovalID: invocation.ApprovalID, CapabilityContext: append([]string(nil), invocation.CapabilityContext...),
		},
		[]packagekernel.ResolutionCandidate{packageResolutionCandidate(pkg, packageID, invocation.NodeID, operation, role)},
		decision,
	)
	if err != nil {
		return PluginInvocation{}, err
	}
	if admission.Resolution.Status != packagekernel.ResolutionResolved {
		reason := "no eligible Package satisfied the requested capability"
		if len(admission.Resolution.Steps) > 0 {
			last := admission.Resolution.Steps[len(admission.Resolution.Steps)-1]
			if strings.TrimSpace(last.Message) != "" {
				reason = last.Message
			}
		}
		return PluginInvocation{}, fmt.Errorf("Package %q cannot satisfy %s: %s", packageID, capability, reason)
	}
	if !admission.Allowed {
		return PluginInvocation{}, fmt.Errorf("Package %q is not authorized for %s", packageID, operation)
	}
	invocation.PackageID = admission.Resolution.SelectedPackageID
	invocation.NodeID = admission.Resolution.SelectedNodeID
	authorization := admission.Authorization
	invocation.Authorization = &authorization
	return invocation, nil
}

func packageRoleForKind(kind pluginprotocol.Kind) packageprotocol.Role {
	switch kind {
	case pluginprotocol.KindWorker:
		return packageprotocol.RoleWorker
	case pluginprotocol.KindOrganizer, pluginprotocol.KindVirtualizer:
		return packageprotocol.RoleOrganizer
	case pluginprotocol.KindManager, pluginprotocol.KindContainer:
		return packageprotocol.RoleManager
	default:
		return packageprotocol.RoleBuilder
	}
}
