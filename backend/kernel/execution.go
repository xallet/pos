package kernel

import (
	"fmt"
	"strings"

	"github.com/akive/xallet/backend/protocol"
)

// ExecutionAdmissionRequest is the provider-neutral request the kernel
// evaluates immediately before a selected Package receives an action.
// CapabilityContext carries workload requirements; Capability is the concrete
// Package capability that must be present for this action.
type ExecutionAdmissionRequest struct {
	ID                string
	Capability        string
	Action            string
	PackageID         string
	NodeID            string
	TargetNodeID      string
	WorkerID          string
	BuilderPackageID  string
	ContainerID       string
	PocketID          string
	ItemID            string
	GrantID           string
	ApprovalID        string
	CapabilityContext []string
}

// ExecutionAdmission is the safe result of resolution plus authorization.
// A resolved but not allowed admission is useful: the caller can preserve
// desired state while waiting for approval without invoking a Package.
type ExecutionAdmission struct {
	Resolution    ResolutionTrail
	Authorization protocol.AuthorizationContext
	Allowed       bool
}

// AdmitExecution resolves the requested capability to an eligible Package
// and Node, then binds the supplied kernel decision to that exact selection.
// Provider code is not involved in either decision.
func AdmitExecution(
	request ExecutionAdmissionRequest,
	candidates []ResolutionCandidate,
	decision protocol.AuthorizationDecisionRecord,
) (ExecutionAdmission, error) {
	request.ID = strings.TrimSpace(request.ID)
	request.Capability = strings.TrimSpace(request.Capability)
	request.Action = strings.TrimSpace(request.Action)
	request.PackageID = strings.TrimSpace(request.PackageID)
	request.NodeID = strings.TrimSpace(request.NodeID)
	request.TargetNodeID = strings.TrimSpace(request.TargetNodeID)
	request.WorkerID = strings.TrimSpace(request.WorkerID)
	request.BuilderPackageID = strings.TrimSpace(request.BuilderPackageID)
	request.ContainerID = strings.TrimSpace(request.ContainerID)
	request.PocketID = strings.TrimSpace(request.PocketID)
	request.ItemID = strings.TrimSpace(request.ItemID)
	request.GrantID = strings.TrimSpace(request.GrantID)
	request.ApprovalID = strings.TrimSpace(request.ApprovalID)
	if request.ID == "" {
		return ExecutionAdmission{}, fmt.Errorf("execution request id is required")
	}
	if request.Action == "" {
		return ExecutionAdmission{}, fmt.Errorf("execution action is required")
	}

	trail, err := ResolveCapability(CapabilityResolutionRequest{
		ID: request.ID, Capability: request.Capability,
		PackageID: request.PackageID, NodeID: request.NodeID,
	}, candidates)
	if err != nil {
		return ExecutionAdmission{}, err
	}
	admission := ExecutionAdmission{Resolution: trail}
	if trail.Status != ResolutionResolved {
		return admission, nil
	}
	selectedBuilderPackageID := ""
	for _, step := range trail.Steps {
		if step.Kind == ResolutionStepBuilder && step.Outcome == "observed" {
			selectedBuilderPackageID = step.ID
			break
		}
	}
	if request.BuilderPackageID != "" && request.BuilderPackageID != selectedBuilderPackageID {
		return ExecutionAdmission{}, fmt.Errorf("requested Builder Package %q does not match resolved Builder Package %q", request.BuilderPackageID, selectedBuilderPackageID)
	}
	if request.BuilderPackageID == "" {
		request.BuilderPackageID = selectedBuilderPackageID
	}

	packageID := trail.SelectedPackageID
	nodeID := trail.SelectedNodeID
	authorizationRequest := protocol.AuthorizationRequest{
		Protocol:          protocol.AuthorizationProtocolVersion,
		RequestID:         request.ID,
		Action:            request.Action,
		Capability:        request.Capability,
		PackageID:         packageID,
		NodeID:            nodeID,
		TargetNodeID:      request.TargetNodeID,
		WorkerID:          request.WorkerID,
		BuilderPackageID:  request.BuilderPackageID,
		ContainerID:       request.ContainerID,
		PocketID:          request.PocketID,
		ItemID:            request.ItemID,
		GrantID:           request.GrantID,
		ApprovalID:        request.ApprovalID,
		CapabilityContext: append([]string(nil), request.CapabilityContext...),
	}
	if decision.RequestID == "" {
		decision.RequestID = request.ID
	}
	if decision.Protocol == "" {
		decision.Protocol = protocol.AuthorizationProtocolVersion
	}
	authorization, err := BuildAuthorizationContext(authorizationRequest, decision)
	if err != nil {
		return ExecutionAdmission{}, err
	}
	admission.Authorization = authorization
	admission.Allowed = authorization.AllowsAction()
	return admission, nil
}
